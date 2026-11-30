package app

import (
	"context"
	"errors"
	"github.com/infrahealth/desktop/internal/domain"
	"testing"
	"time"
)

func TestTargetAutomaticNames(t *testing.T) {
	for _, test := range []struct{ endpoint, want string }{
		{"server.example:22", "server.example"}, {"https://server.example:8443/path", "server.example"},
		{"[2001:db8::1]:22", "2001:db8::1"}, {"2001:db8::1", "2001:db8::1"},
	} {
		got := resolveTargetName(context.Background(), test.endpoint, func(ctx context.Context, ip string) ([]string, error) { return nil, errors.New("no PTR") })
		if got != test.want {
			t.Fatalf("%s: got %q, want %q", test.endpoint, got, test.want)
		}
	}
	got := resolveTargetName(context.Background(), "192.0.2.1:22", func(ctx context.Context, ip string) ([]string, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 2*time.Second {
			t.Fatal("DNS lookup must be bounded")
		}
		return []string{"server.example."}, nil
	})
	if got != "server.example" {
		t.Fatal(got)
	}
	got = resolveTargetName(context.Background(), "192.0.2.1", func(context.Context, string) ([]string, error) { return nil, context.DeadlineExceeded })
	if got != "192.0.2.1" {
		t.Fatal(got)
	}
}

func TestServiceSavesTargetWithoutManualNameAndKeepsCustomName(t *testing.T) {
	service, _, _ := newServiceTest(t, nil)
	for _, name := range []string{"", "Production database"} {
		target, validation, err := service.SaveTarget(context.Background(), TargetInput{Name: name, CheckerKey: domain.CheckerDeterministic, Endpoint: "https://server.example:8443/health", Enabled: true})
		want := name
		if want == "" {
			want = "server.example"
		}
		if err != nil || len(validation) != 0 || target.Name != want {
			t.Fatalf("target=%#v validation=%v err=%v", target, validation, err)
		}
	}
}
