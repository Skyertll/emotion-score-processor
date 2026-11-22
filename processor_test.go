package main

import (
	"errors"
	"math"
	"testing"
)

// Checkpoint 1 regression tests: original validation and score calculations.
func TestValidateScores(t *testing.T) {
	tests := []struct {
		name    string
		input   EmotionScores
		wantErr error
	}{
		{name: "valid", input: EmotionScores{Happy: .65, Sad: .08, Angry: .04, Neutral: .20, Surprise: .03}},
		{name: "negative", input: EmotionScores{Happy: 1.1, Sad: -.1}, wantErr: ErrInvalidScore},
		{name: "above one", input: EmotionScores{Happy: 1.1}, wantErr: ErrInvalidScore},
		{name: "bad sum", input: EmotionScores{Happy: .6, Neutral: .2}, wantErr: ErrInvalidScoreSum},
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
		name                   string
		input                  EmotionScores
		dominant               string
		score, gap, nonNeutral float64
		ambiguous              bool
	}{
		{name: "happy leader", input: EmotionScores{Happy: .65, Sad: .08, Angry: .04, Neutral: .20, Surprise: .03}, dominant: "Happy", score: .65, gap: .45, nonNeutral: .80},
		{name: "tied leaders", input: EmotionScores{Happy: .40, Neutral: .40, Sad: .20}, dominant: "Happy", score: .40, gap: 0, nonNeutral: .60, ambiguous: true},
		{name: "neutral only", input: EmotionScores{Neutral: 1}, dominant: "Neutral", score: 1, gap: 1, nonNeutral: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := (EmotionProcessor{}).Process(tt.input)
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
