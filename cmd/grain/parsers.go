package main

import (
	"fmt"
	"strconv"
	"strings"
)

func parseIntSlice(s string) ([]int64, error) {
	parts := strings.Split(s, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		v, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid int %q: %w", t, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected comma-separated integers, got %q", s)
	}
	return out, nil
}

func parseFloatSlice(s string) ([]float64, error) {
	parts := strings.Split(s, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float %q: %w", t, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected comma-separated floats, got %q", s)
	}
	return out, nil
}

func parseIntMatrix(s string) ([][]int64, error) {
	rows := strings.Split(s, ";")
	out := make([][]int64, 0, len(rows))
	for _, r := range rows {
		t := strings.TrimSpace(r)
		if t == "" {
			continue
		}
		vals, err := parseIntSlice(t)
		if err != nil {
			return nil, err
		}
		out = append(out, vals)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected semicolon-separated integer rows, got %q", s)
	}
	return out, nil
}
