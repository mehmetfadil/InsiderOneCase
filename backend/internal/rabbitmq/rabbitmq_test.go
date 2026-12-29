package rabbitmq

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestReconnectsAfterBrokerOutage(t *testing.T) {
	broker := startBroker(t, "127.0.0.1:0")
	conn, err := Connect("amqp://guest:guest@" + broker.addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	waitForPing(t, conn, true)
	broker.stop()
	waitForPing(t, conn, false)
	startBroker(t, broker.addr)
	waitForPing(t, conn, true)
}

func TestConnectWithoutBroker(t *testing.T) {
	conn, err := Connect("amqp://guest:guest@127.0.0.1:1")
	if err != nil {
		t.Fatalf("a missing broker must not stop the service from starting: %v", err)
	}
	if conn.Ping(context.Background()) == nil {
		t.Error("Ping succeeded without a broker")
	}

	closed := make(chan struct{})
	go func() { conn.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Error("Close waited for the retry delay")
	}
}

func TestCloseDuringHandshakeWithSilentBroker(t *testing.T) {
	original := dialTimeout
	dialTimeout = 200 * time.Millisecond
	t.Cleanup(func() { dialTimeout = original })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	handshaking := make(chan net.Conn, 1)
	go func() {
		server, err := ln.Accept()
		if err != nil {
			return
		}
		// The client has sent its greeting and now waits for an answer.
		_, _ = io.CopyN(io.Discard, server, int64(len("AMQP0091")))
		handshaking <- server
	}()

	conn, err := Connect("amqp://guest:guest@" + ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	select {
	case server := <-handshaking:
		defer server.Close()
	case <-time.After(5 * time.Second):
		t.Fatal("the client did not start the handshake")
	}

	closed := make(chan struct{})
	go func() { conn.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("Close hangs while the broker does not answer the handshake")
	}
}

func TestConnectRejectsInvalidURLWithoutLeakingIt(t *testing.T) {
	_, err := Connect("amqp://user:s3cret/x@rabbitmq")
	if err == nil {
		t.Fatal("Connect accepted an invalid URL")
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Errorf("error leaks the password: %v", err)
	}
}

func waitForPing(t *testing.T, conn *Connection, up bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for (conn.Ping(context.Background()) == nil) != up {
		if time.Now().After(deadline) {
			t.Fatalf("connection did not become up=%v in time", up)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// fakeBroker speaks just enough AMQP 0-9-1 to open a connection.
type fakeBroker struct {
	addr string
	stop func()
}

func startBroker(t *testing.T, addr string) fakeBroker {
	t.Helper()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop := func() { cancel(); ln.Close() }
	t.Cleanup(stop)
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			context.AfterFunc(ctx, func() { conn.Close() })
			go handshake(conn)
		}
	}()
	return fakeBroker{addr: ln.Addr().String(), stop: stop}
}

func handshake(conn net.Conn) {
	const (
		start  = "\x00\x0a\x00\x0a\x00\x09\x00\x00\x00\x00\x00\x00\x00\x05PLAIN\x00\x00\x00\x05en_US"
		tune   = "\x00\x0a\x00\x1e\x00\x00\x00\x02\x00\x00\x00\x00" // no channel limit, 128 KiB frames, no heartbeat
		openOk = "\x00\x0a\x00\x29\x00"
	)
	if _, err := io.CopyN(io.Discard, conn, int64(len("AMQP0091"))); err != nil {
		return
	}
	writeFrame(conn, start)
	readFrame(conn) // start-ok
	writeFrame(conn, tune)
	readFrame(conn) // tune-ok
	readFrame(conn) // open
	writeFrame(conn, openOk)
	readFrame(conn) // close
	writeFrame(conn, "\x00\x0a\x00\x33")
}

func writeFrame(w io.Writer, payload string) {
	header := binary.BigEndian.AppendUint32([]byte{1, 0, 0}, uint32(len(payload)))
	_, _ = io.WriteString(w, string(header)+payload+"\xce")
}

func readFrame(r io.Reader) {
	header := make([]byte, 7)
	if _, err := io.ReadFull(r, header); err == nil {
		_, _ = io.CopyN(io.Discard, r, int64(binary.BigEndian.Uint32(header[3:]))+1)
	}
}
