package main

import "testing"

func TestLocalModelRegistry(t *testing.T) {
	tests := []struct {
		id       string
		filename string
	}{
		{LocalModel350MQ8, "LFM2.5-350M-Q8_0.gguf"},
		{LocalModel12BQ6, "LFM2.5-1.2B-Instruct-Q6_K.gguf"},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			spec, err := localModelSpec(tt.id)
			if err != nil {
				t.Fatalf("localModelSpec returned error: %v", err)
			}
			if spec.Filename != tt.filename {
				t.Fatalf("filename = %q, want %q", spec.Filename, tt.filename)
			}
		})
	}
}

func TestLocalModelRegistryRejectsUnknownModel(t *testing.T) {
	if _, err := localModelSpec("missing"); err == nil {
		t.Fatal("localModelSpec accepted unknown model")
	}
}

func TestNormalizeBackend(t *testing.T) {
	if got := normalizeBackend("local"); got != BackendLocal {
		t.Fatalf("normalizeBackend(local) = %q", got)
	}
	if got := normalizeBackend(""); got != BackendCloud {
		t.Fatalf("normalizeBackend(empty) = %q", got)
	}
}
