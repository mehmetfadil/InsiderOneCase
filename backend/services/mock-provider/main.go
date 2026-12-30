// Command mock-provider imitates an external SMS and email provider.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/mehmetfadil/InsiderOneCase/backend/internal/health"
	"github.com/mehmetfadil/InsiderOneCase/backend/internal/service"
	"github.com/mehmetfadil/InsiderOneCase/backend/services/mock-provider/provider"
)

// keysFile is on a volume, so the keys survive a new container.
const keysFile = "/data/accepted-keys"

func main() {
	service.Main("mock-provider", service.Commands{"": run})
}

func run(ctx context.Context) error {
	faults, err := loadFaults()
	if err != nil {
		return err
	}
	store, err := provider.OpenStore(keysFile)
	if err != nil {
		return err
	}
	defer store.Close()

	mux := http.NewServeMux()
	health.RegisterLive(mux)
	mux.Handle("/", provider.Handler(store, faults))
	return service.Serve(ctx, mux)
}

func loadFaults() (provider.Faults, error) {
	var problems []error
	percent := func(name string, fallback float64) float64 {
		value := os.Getenv(name)
		if value == "" {
			return fallback
		}
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || !(n >= 0 && n <= 100) {
			problems = append(problems, fmt.Errorf("%s must be a number from 0 to 100", name))
		}
		return n
	}
	faults := provider.Faults{
		TemporaryError: percent("MOCK_TEMPORARY_ERROR_PERCENT", 5),
		RateLimit:      percent("MOCK_RATE_LIMIT_PERCENT", 2),
		Delay:          percent("MOCK_DELAY_PERCENT", 5),
		Drop:           percent("MOCK_DROP_PERCENT", 1),
		MaxDelay:       7 * time.Second,
	}
	if value := os.Getenv("MOCK_MAX_DELAY"); value != "" {
		d, err := time.ParseDuration(value)
		if err != nil || d < 0 {
			problems = append(problems, errors.New("MOCK_MAX_DELAY must be a duration such as 7s"))
		}
		faults.MaxDelay = d
	}
	if faults.TemporaryError+faults.RateLimit+faults.Delay+faults.Drop > 100 {
		problems = append(problems, errors.New("the MOCK_*_PERCENT values add up to more than 100"))
	}
	return faults, errors.Join(problems...)
}
