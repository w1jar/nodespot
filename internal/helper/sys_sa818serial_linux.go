package helper

import "github.com/w1jar/nodespot/internal/native/radio/sa818"

func sa818DefaultProbe(path string) error { return sa818.Probe(path, sa818.ProbeTimeout) }
