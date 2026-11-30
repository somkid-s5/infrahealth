package credential

import (
	"context"
	"testing"
)

func TestMemoryProviderStoresMaterialOutsideApplicationModels(t *testing.T) {
	provider := NewMemoryProvider()
	material := Material{Username: "operator", Password: "secret-value", Token: "token-value"}
	if err := provider.Put(context.Background(), "profile-1", material); err != nil {
		t.Fatal(err)
	}
	got, err := provider.Get(context.Background(), "profile-1")
	if err != nil {
		t.Fatal(err)
	}
	if got != material {
		t.Fatalf("Get() = %#v, want %#v", got, material)
	}
	if _, err := provider.Get(context.Background(), "missing"); err != ErrNotFound {
		t.Fatalf("missing Get() error = %v, want ErrNotFound", err)
	}
}
