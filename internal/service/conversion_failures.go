package service

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Conversion failures outlive a restart (0.154.0, Dave 2026-12-22). The
// docling queue keeps why each file failed in memory; a restart forgot it,
// so a file that couldn't be converted just sat there with no word on why.
// At a clean stop they go to conversion-failures.json in the data folder and
// are read back (and the file removed) when the queue starts.

const conversionFailuresFile = "conversion-failures.json"

type savedConversionFailure struct {
	Why    string    `json:"why"`
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
	Due    time.Time `json:"due,omitempty"`
	Soon   bool      `json:"soon,omitempty"`
	GaveUp bool      `json:"gaveUp,omitempty"`
	Tries  int       `json:"tries,omitempty"`
}

// saveFailures writes the queue's failures to dir.
func (q *doclingQueue) saveFailures(dir string) {
	if q == nil || dir == "" {
		return
	}
	q.mu.Lock()
	out := make(map[string]savedConversionFailure, len(q.failures))
	for key, f := range q.failures {
		out[key] = savedConversionFailure{Why: f.why, Reason: f.reason, At: f.at, Due: f.due, Soon: f.soon, GaveUp: f.gaveUp, Tries: f.tries}
	}
	q.mu.Unlock()
	path := filepath.Join(dir, conversionFailuresFile)
	if len(out) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := json.Marshal(map[string]any{"version": 1, "failures": out})
	if err == nil {
		err = os.WriteFile(path, b, 0o600)
	}
	if err != nil {
		log.Printf("docling: conversion failures not saved: %v", err)
	}
}

// restoreFailures reads failures saved at the last stop, so each file keeps
// its word and its time to try again; given-up ones aren't tried again by
// themselves.
func (q *doclingQueue) restoreFailures(dir string, now time.Time) {
	if q == nil || dir == "" {
		return
	}
	path := filepath.Join(dir, conversionFailuresFile)
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)
	var in struct {
		Version  int                               `json:"version"`
		Failures map[string]savedConversionFailure `json:"failures"`
	}
	if err := json.Unmarshal(b, &in); err != nil || in.Version != 1 {
		log.Printf("docling: %s not read", conversionFailuresFile)
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	n := 0
	for key, f := range in.Failures {
		if n >= doclingGaveUpMax {
			break
		}
		if !f.GaveUp && now.After(f.Due) {
			continue
		}
		q.failures[key] = doclingFailure{why: f.Why, reason: f.Reason, at: f.At, due: f.Due, soon: f.Soon, gaveUp: f.GaveUp, tries: f.Tries}
		if f.GaveUp {
			q.gaveUp[key] = true
		} else {
			// Rests as long as it had left before its next try.
			q.failed[key] = f.Due.Add(-doclingRetryAfter)
			q.tries[key] = f.Tries
		}
		n++
	}
	log.Printf("docling: %d conversion failures restored", n)
}
