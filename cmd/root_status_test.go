package cmd

import (
	"errors"
	"testing"

	"github.com/Harrison-Blair/hive/cmd/common"
	"github.com/Harrison-Blair/hive/internal/coordinator"
)

func TestHiveExitsWithTheStatusOfTheHarness(t *testing.T) {
	var status *common.StatusError
	if err := harnessStatus(&coordinator.ExitError{Status: 7}); !errors.As(err, &status) || status.Status != 7 {
		t.Fatalf("harnessStatus(exit 7) = %v; want status 7", err)
	}
	boom := errors.New("boom")
	if err := harnessStatus(boom); err != boom {
		t.Fatalf("harnessStatus(boom) = %v; want boom", err)
	}
	if err := harnessStatus(nil); err != nil {
		t.Fatalf("harnessStatus(nil) = %v; want nil", err)
	}
}
