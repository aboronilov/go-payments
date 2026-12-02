package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/aboronilov/go-payments/internal/platform/config"
)

func TestEnvReportsEveryProblem(t *testing.T) {
	vars := map[string]string{
		"PORT": "eighty",
		"MODE": "fast",
		"NAME": "   ",
	}

	env := config.New(func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	})

	port := env.Int("PORT", 8080)
	env.OneOf("MODE", "safe", "safe", "strict")
	env.Required("NAME")
	timeout := env.Duration("TIMEOUT", time.Second*5)

	if port != 8080 || timeout != time.Second*5 {
		t.Errorf("got port %d and timeout %s and wanted 8080", port, timeout)
	}

	err := env.Err()
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	for _, key := range []string{"PORT", "MODE", "NAME"} {
		if !strings.Contains(err.Error(), key+":") {
			t.Errorf("error does not metion %s: \n%v", key, err)
		}
	}

}
