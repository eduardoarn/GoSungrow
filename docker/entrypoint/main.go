// Container entrypoint. Replaces the Home Assistant add-on run.sh: it reads
// /data/options.json, exports the GOSUNGROW_* variables and starts the MQTT sync.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	binary      = "/usr/local/bin/GoSungrow"
	optionsFile = "/data/options.json"
)

var variables = map[string]string{
	"sungrow_user":     "GOSUNGROW_USER",
	"sungrow_password": "GOSUNGROW_PASSWORD",
	"sungrow_host":     "GOSUNGROW_HOST",
	"sungrow_appkey":   "GOSUNGROW_APPKEY",
	"sungrow_timeout":  "GOSUNGROW_TIMEOUT",
	"debug":            "GOSUNGROW_DEBUG",
	"mqtt_host":        "GOSUNGROW_MQTT_HOST",
	"mqtt_port":        "GOSUNGROW_MQTT_PORT",
	"mqtt_user":        "GOSUNGROW_MQTT_USER",
	"mqtt_password":    "GOSUNGROW_MQTT_PASSWORD",
}

// loadOptions exports the options file. Environment variables are used for any
// option that is absent or empty, and the file itself is optional.
func loadOptions(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		data, err = []byte("{}"), nil
	}
	if err != nil {
		return err
	}

	var options map[string]interface{}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.UseNumber()
	if err = decoder.Decode(&options); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", path, err)
	}

	for key, env := range variables {
		value := ""
		if v, ok := options[key]; ok && v != nil && v != false {
			value = fmt.Sprint(v)
		}
		if value == "" {
			continue
		}
		if key == "sungrow_timeout" {
			value += "s"
		}
		if err = os.Setenv(env, value); err != nil {
			return err
		}
	}

	defaults := map[string]string{
		"GOSUNGROW_TIMEOUT":   "",
		"GOSUNGROW_MQTT_HOST": "core-mosquitto",
		"GOSUNGROW_MQTT_PORT": "1883",
	}
	for env, value := range defaults {
		if value != "" && os.Getenv(env) == "" {
			if err = os.Setenv(env, value); err != nil {
				return err
			}
		}
	}

	return nil
}

func fail(step string, err error) {
	log.Printf("ERROR: %s failed: %v", step, err)
	// Avoid hammering the API, (and locking the account), on restart loops.
	time.Sleep(30 * time.Second)
	os.Exit(1)
}

func run(output io.Writer, args ...string) {
	cmd := exec.Command(binary, args...)
	cmd.Stdout, cmd.Stderr = output, os.Stderr
	if err := cmd.Run(); err != nil {
		fail(strings.Join(args, " "), err)
	}
}

func main() {
	if err := os.Setenv("HOME", "/data"); err != nil {
		fail("setup", err)
	}
	if err := loadOptions(optionsFile); err != nil {
		fail("reading options", err)
	}

	// Any arguments are passed straight to GoSungrow, for troubleshooting.
	args := os.Args[1:]
	if len(args) == 0 {
		log.Print("Writing GoSungrow config ...")
		// "config write" prints every setting, including the passwords.
		run(io.Discard, "config", "write")
		log.Printf("Login to iSolarCloud using gateway %s ...", os.Getenv("GOSUNGROW_HOST"))
		run(os.Stdout, "api", "login")
		log.Print("Syncing data ...")
		args = []string{"mqtt", "run"}
	}

	// Replace this process, so that GoSungrow receives the stop signals.
	err := syscall.Exec(binary, append([]string{binary}, args...), os.Environ())
	fail(strings.Join(args, " "), err)
}
