// Package rabbitmq keeps a connection to RabbitMQ open across broker outages.
package rabbitmq

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const retryDelay = 2 * time.Second

// dialTimeout is a variable only so that tests can shorten it.
var dialTimeout = 5 * time.Second

var errNotConnected = errors.New("not connected to RabbitMQ")

// Connection is a RabbitMQ connection that reconnects until it is closed.
type Connection struct {
	current atomic.Pointer[amqp.Connection]
	cancel  context.CancelFunc
	done    chan struct{}
}

// Connect starts connecting in the background, so a service can start and stay
// alive without a broker. It fails only if url is invalid.
func Connect(url string) (*Connection, error) {
	if _, err := amqp.ParseURI(url); err != nil {
		// The parser's error can contain the password, so it is not passed on.
		return nil, errors.New("invalid RabbitMQ URL")
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Connection{cancel: cancel, done: make(chan struct{})}
	go c.run(ctx, url)
	return c, nil
}

// Ping returns an error while there is no open connection.
func (c *Connection) Ping(context.Context) error {
	if conn := c.current.Load(); conn == nil || conn.IsClosed() {
		return errNotConnected
	}
	return nil
}

// Close stops reconnecting and closes the connection.
func (c *Connection) Close() {
	c.cancel()
	<-c.done
}

func (c *Connection) run(ctx context.Context, url string) {
	defer close(c.done)
	for {
		if err := c.hold(ctx, url); ctx.Err() == nil {
			slog.Warn("RabbitMQ unavailable, retrying", "error", err, "delay", retryDelay.String())
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(retryDelay):
		}
	}
}

// hold opens a connection and blocks until it is lost or ctx is done.
func (c *Connection) hold(ctx context.Context, url string) error {
	conn, err := amqp.DialConfig(url, amqp.Config{
		Dial: func(network, addr string) (net.Conn, error) { return dial(ctx, network, addr) },
	})
	if err != nil {
		return err
	}
	lost := conn.NotifyClose(make(chan *amqp.Error, 1))
	c.current.Store(conn)
	slog.Info("connected to RabbitMQ")

	select {
	case <-ctx.Done():
		return conn.CloseDeadline(time.Now().Add(dialTimeout))
	case err, ok := <-lost:
		if !ok {
			return errNotConnected
		}
		return err
	}
}

// dial is amqp.DefaultDial with cancellation, so that Close does not have to
// wait for an unreachable broker.
func dial(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := net.Dialer{Timeout: dialTimeout}
	conn, err := dialer.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	// Limits the AMQP handshake. The library clears it once the connection is open.
	if err := conn.SetDeadline(time.Now().Add(dialTimeout)); err != nil {
		return nil, errors.Join(err, conn.Close())
	}
	return conn, nil
}
