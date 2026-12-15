package main

import (
	"log"
	"os"
	"strconv"
)

// setupLogger creates the logging component.
// Configuration is provided through .env file
func setupLogger() {
	logEnabled, err := strconv.ParseBool(os.Getenv("LOG_MESSAGES"))
	if err != nil {
		logEnabled = true // fallback to true
	}
	if !logEnabled {
		// Keep creating the configured log file for compatibility, but do not
		// keep a handle to it open.
		if logfile := os.Getenv("LOG_FILE_NAME"); logfile != "" {
			if f, err := os.OpenFile(logfile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666); err == nil {
				_ = f.Close()
			}
		}
		if devNull, err := os.OpenFile(os.DevNull, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666); err == nil {
			log.SetOutput(devNull)
		}
		return
	}
	logfile := os.Getenv("LOG_FILE_NAME")
	if logfile == "" {
		return // keep the default stderr output
	}
	file, err := os.OpenFile(logfile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	log.SetOutput(file)
}
