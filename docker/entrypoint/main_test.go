package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOptions(t *testing.T) {
	for _, env := range variables {
		t.Setenv(env, "")
	}
	t.Setenv("GOSUNGROW_USER", "from-env")

	path := filepath.Join(t.TempDir(), "options.json")
	if err := os.WriteFile(path, []byte(`{"sungrow_timeout":60,"mqtt_port":1883,"debug":false,"sungrow_user":""}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := loadOptions(path); err != nil {
		t.Fatal(err)
	}

	want := map[string]string{
		"GOSUNGROW_TIMEOUT":   "60s",
		"GOSUNGROW_MQTT_PORT": "1883",
		"GOSUNGROW_MQTT_HOST": "core-mosquitto",
		"GOSUNGROW_DEBUG":     "",
		"GOSUNGROW_USER":      "from-env",
	}
	for env, value := range want {
		if got := os.Getenv(env); got != value {
			t.Errorf("%s: got %q, want %q", env, got, value)
		}
	}
}
