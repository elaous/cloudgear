package neon

import (
	"context"
	"strings"
	"testing"

	"github.com/elaous/cloudgear/cli/internal/apply"
	"github.com/elaous/cloudgear/cli/internal/jsonx"
)

func adopter(f *fakeNeon) apply.Adopter { return f.driver().(apply.Adopter) }

func TestAdoptRecordsAMatchingProjectWithoutAllowDestroy(t *testing.T) {
	f := newFake(t, fakeProject{"old", "app", "aws-us-east-1", 17})
	got, err := adopter(f).Adopt(context.Background(), desired(map[string]string{"region": "aws-us-east-1", "allow_destroy": "true"}), nil, apply.AdoptHint{})
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if outputsMap(got.Outputs)["project_id"] != "old" || len(got.Notes) != 0 {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(jsonx.MarshalCompact(got.Spec), "allow_destroy") || !strings.Contains(jsonx.MarshalCompact(got.Spec), "aws-us-east-1") {
		t.Fatal(jsonx.MarshalCompact(got.Spec))
	}
	if f.posted() {
		t.Fatal("adopt created something")
	}
}

func TestAdoptIsNilWhenMissingAndNotesADifferentRegion(t *testing.T) {
	f := newFake(t)
	got, err := adopter(f).Adopt(context.Background(), desired(nil), nil, apply.AdoptHint{})
	if err != nil || got != nil {
		t.Fatal(got, err)
	}
	f = newFake(t, fakeProject{"old", "app", "aws-us-east-1", 17})
	got, err = adopter(f).Adopt(context.Background(), desired(map[string]string{"region": "aws-eu-central-1"}), nil, apply.AdoptHint{})
	if err != nil || got == nil || len(got.Notes) != 1 || !strings.Contains(got.Notes[0], "region is aws-us-east-1") {
		t.Fatal(got, err)
	}
	if jsonx.MarshalCompact(got.Spec) != `{"physical_name":"app"}` {
		t.Fatal(jsonx.MarshalCompact(got.Spec))
	}
}
