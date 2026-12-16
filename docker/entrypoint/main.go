// Container entrypoint. Replaces the Home Assistant add-on run.sh: it reads
// /data/options.json, exports the GOSUNGROW_* variables, starts the MQTT sync and
// restarts it, with increasing delays, when it fails.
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
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const (
	binary      = "/usr/local/bin/GoSungrow"
	optionsFile = "/data/options.json"

	// Every retry logs in again, and too many logins get the account or the
	// public IP address blocked.
	firstDelay = time.Minute
	maxDelay   = time.Hour
	// A sync that lasted this long was working, so the delay starts over.
	healthyAfter = 15 * time.Minute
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
	// Don't spin on restart loops.
	time.Sleep(30 * time.Second)
	os.Exit(1)
}

// nextDelay returns how long to wait before retrying, given the previous delay
// and how long the last attempt ran.
func nextDelay(previous, ran time.Duration) time.Duration {
	if previous == 0 || ran >= healthyAfter {
		return firstDelay
	}
	if previous*2 > maxDelay {
		return maxDelay
	}
	return previous * 2
}

// run executes GoSungrow and waits for it. A stop signal is forwarded to it and
// ends the entrypoint.
func run(stop <-chan os.Signal, output io.Writer, args ...string) error {
	cmd := exec.Command(binary, args...)
	cmd.Stdout, cmd.Stderr = output, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}

	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	select {
	case err := <-done:
		return err
	case s := <-stop:
		_ = cmd.Process.Signal(s)
		<-done
		os.Exit(0)
		return nil
	}
}

// sync logs in and runs the MQTT sync, which only returns on failure.
func sync(stop <-chan os.Signal) (time.Duration, error) {
	log.Printf("Login to iSolarCloud using gateway %s ...", os.Getenv("GOSUNGROW_HOST"))
	if err := run(stop, os.Stdout, "api", "login"); err != nil {
		return 0, fmt.Errorf("api login: %w", err)
	}

	log.Print("Syncing data ...")
	started := time.Now()
	err := run(stop, os.Stdout, "mqtt", "run")
	if err == nil {
		err = errors.New("stopped unexpectedly")
	}
	return time.Since(started), fmt.Errorf("mqtt run: %w", err)
}

func main() {
	if err := os.Setenv("HOME", "/data"); err != nil {
		fail("setup", err)
	}
	if err := loadOptions(optionsFile); err != nil {
		fail("reading options", err)
	}

	// Any arguments are passed straight to GoSungrow, for troubleshooting.
	if args := os.Args[1:]; len(args) > 0 {
		err := syscall.Exec(binary, append([]string{binary}, args...), os.Environ())
		fail(strings.Join(args, " "), err)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	log.Print("Writing GoSungrow config ...")
	// "config write" prints every setting, including the passwords.
	if err := run(stop, io.Discard, "config", "write"); err != nil {
		fail("config write", err)
	}

	var delay time.Duration
	for {
		ran, err := sync(stop)
		delay = nextDelay(delay, ran)
		log.Printf("ERROR: %v. Retrying in %s ...", err, delay)

		select {
		case <-time.After(delay):
		case <-stop:
			return
		}
	}
}
