package main

import (
	"errors"
	"math"
	"testing"
)

func TestValidateScores(t *testing.T) {
	tests := []struct {
		name    string
		input   EmotionScores
		wantErr error
	}{
		{name: "valid", input: EmotionScores{Happy: 0.65, Sad: 0.08, Angry: 0.04, Neutral: 0.20, Surprise: 0.03}},
		{name: "negative", input: EmotionScores{Happy: 1.1, Sad: -0.1}, wantErr: ErrInvalidScore},
		{name: "above one", input: EmotionScores{Happy: 1.1}, wantErr: ErrInvalidScore},
		{name: "bad sum", input: EmotionScores{Happy: 0.6, Neutral: 0.2}, wantErr: ErrInvalidScoreSum},
		{name: "NaN", input: EmotionScores{Happy: math.NaN()}, wantErr: ErrInvalidScore},
		{name: "infinity", input: EmotionScores{Happy: math.Inf(1)}, wantErr: ErrInvalidScore},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.input.Validate()
			if tt.wantErr == nil && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("expected %v, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestProcessScores(t *testing.T) {
	tests := []struct {
		name       string
		input      EmotionScores
		dominant   string
		score      float64
		gap        float64
		nonNeutral float64
		ambiguous  bool
	}{
		{name: "happy leader", input: EmotionScores{Happy: 0.65, Sad: 0.08, Angry: 0.04, Neutral: 0.20, Surprise: 0.03}, dominant: "Happy", score: 0.65, gap: 0.45, nonNeutral: 0.80},
		{name: "tied leaders", input: EmotionScores{Happy: 0.40, Neutral: 0.40, Sad: 0.20}, dominant: "Happy", score: 0.40, gap: 0, nonNeutral: 0.60, ambiguous: true},
		{name: "neutral only", input: EmotionScores{Neutral: 1}, dominant: "Neutral", score: 1, gap: 1, nonNeutral: 0},
	}
	processor := EmotionProcessor{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := processor.Process(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if got.DominantEmotion != tt.dominant || got.IsAmbiguous != tt.ambiguous {
				t.Fatalf("unexpected result: %+v", got)
			}
			near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
			if !near(got.DominantScore, tt.score) || !near(got.ConfidenceGap, tt.gap) || !near(got.NonNeutralScore, tt.nonNeutral) {
				t.Fatalf("unexpected numeric result: %+v", got)
			}
		})
	}
}
