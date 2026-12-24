package main

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"strings"
)

// envFile holds the settings read from .env, if one exists.
var envFile = loadEnvFile(".env")

// getenv returns a setting from .env first, then from the process environment.
// An empty value in .env counts as unset, so the process environment is used.
func getenv(key string) string {
	if v := envFile[key]; v != "" {
		return v
	}

	return os.Getenv(key)
}

// loadEnvFile reads KEY=VALUE lines from path. A missing file is not an error.
func loadEnvFile(path string) map[string]string {
	f, err := os.Open(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("env: cannot read %s: %v", path, err)
		}

		return nil
	}

	defer f.Close()
	vals, err := parseEnv(f)
	if err != nil {
		log.Printf("env: cannot read %s: %v", path, err)
	}

	return vals
}

// parseEnv reads lines like `KEY=VALUE`, `export KEY=VALUE`, `KEY="quoted value"`.
// Blank lines and lines starting with # are skipped; ` #` starts a comment after an unquoted value.
func parseEnv(r io.Reader) (map[string]string, error) {
	vals := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			continue
		}

		vals[key] = unquote(strings.TrimSpace(val))
	}

	return vals, sc.Err()
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		if end := strings.IndexByte(v[1:], v[0]); end >= 0 {
			return v[1 : end+1]
		}
	}

	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}

	return v
}
