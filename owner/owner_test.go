package owner

import (
	"errors"
	"strings"
	"testing"
)

func TestOverrides(t *testing.T) {
	if Overrides(nil) || Overrides([]Option{}) {
		t.Fatal("no option means no override")
	}
	if !Overrides([]Option{Override()}) {
		t.Fatal("Override must be detected")
	}
}

func TestRefuseWrapsErrHumanOwnedAndNamesTheField(t *testing.T) {
	err := Refuse("criticality")

	if !errors.Is(err, ErrHumanOwned) || !strings.Contains(err.Error(), "criticality") {
		t.Fatalf("Refuse = %v", err)
	}
}
