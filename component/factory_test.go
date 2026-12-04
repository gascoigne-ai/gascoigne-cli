package component

import (
	"reflect"
	"testing"
)

type fakeConfig struct {
	Limit int
	Label string
}

type fakeComponent struct{ Nop }

func TestNewOptimizerFactory(t *testing.T) {
	built := &fakeComponent{}
	var received *fakeConfig
	subject := NewOptimizerFactory("fake", "kin",
		func() *fakeConfig { return &fakeConfig{Limit: 7, Label: "default"} },
		func(config *fakeConfig) Component {
			received = config
			return built
		})

	if got := subject.Type(); got != "fake" {
		t.Fatalf("Type() = %q, want %q", got, "fake")
	}
	if got := subject.Kind(); got != KindOptimizer {
		t.Fatalf("Kind() = %v, want %v", got, KindOptimizer)
	}
	if got := subject.Family(); got != "kin" {
		t.Fatalf("Family() = %q, want %q", got, "kin")
	}

	first, firstOK := subject.DefaultConfig().(*fakeConfig)
	second, secondOK := subject.DefaultConfig().(*fakeConfig)
	if !firstOK || !secondOK {
		t.Fatal("DefaultConfig() is not a *fakeConfig")
	}
	if first == second {
		t.Error("DefaultConfig() returned the same pointer twice")
	}
	want := fakeConfig{Limit: 7, Label: "default"}
	for _, got := range []*fakeConfig{first, second} {
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("DefaultConfig() = %+v, want %+v", *got, want)
		}
	}

	created, err := subject.Create(t.Context(), Settings{}, first)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if received != first {
		t.Errorf("build received %p, want %p", received, first)
	}
	if created != Component(built) {
		t.Errorf("Create() = %v, want the component build returned", created)
	}
}
