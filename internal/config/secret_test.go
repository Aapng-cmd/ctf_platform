package config

import "testing"

func TestSessionSecret(t *testing.T) {
	dir := t.TempDir()
	good := "0123456789abcdef0123456789abcdef"
	if got, gen, err := SessionSecret(good, dir); err != nil || gen || got != good {
		t.Fatalf("a strong key was replaced: %q %v %v", got, gen, err)
	}
	first := ""
	for _, weak := range []string{"", "short", "change-this-to-a-long-random-string", Load().SecretKey} {
		got, gen, err := SessionSecret(weak, dir)
		if err != nil || !gen || got == weak || len(got) != 64 {
			t.Fatalf("weak key %q kept: %q %v %v", weak, got, gen, err)
		}
		if first != "" && got != first {
			t.Fatal("the generated key changed between starts")
		}
		first = got
	}
}
