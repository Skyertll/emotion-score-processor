package main

import (
	"fmt"
	"math"
)

const (
	sumTolerance       = 1e-6
	ambiguityThreshold = 0.10
)

type Processor interface {
	Process(scores EmotionScores) (EmotionResult, error)
}
type EmotionProcessor struct{}
type namedScore struct {
	name  string
	value float64
}

func (s EmotionScores) entries() []namedScore {
	return []namedScore{
		{"Happy", s.Happy}, {"Sad", s.Sad}, {"Angry", s.Angry},
		{"Neutral", s.Neutral}, {"Surprise", s.Surprise},
		{"Fear", s.Fear}, {"Disgust", s.Disgust},
	}
}

func (s EmotionScores) Validate() error {
	sum := 0.0
	for _, entry := range s.entries() {
		if math.IsNaN(entry.value) || math.IsInf(entry.value, 0) || entry.value < 0 || entry.value > 1 {
			return fmt.Errorf("%w: %s = %v", ErrInvalidScore, entry.name, entry.value)
		}
		sum += entry.value
	}
	if math.Abs(sum-1) > sumTolerance {
		return fmt.Errorf("%w: got %.8f", ErrInvalidScoreSum, sum)
	}
	return nil
}

// Process is the original Checkpoint 1 domain logic, unchanged.
func (EmotionProcessor) Process(scores EmotionScores) (EmotionResult, error) {
	if err := scores.Validate(); err != nil {
		return EmotionResult{}, err
	}
	entries := scores.entries()
	leader := entries[0]
	second := 0.0
	for i := 1; i < len(entries); i++ {
		candidate := entries[i]
		if candidate.value > leader.value {
			second = leader.value
			leader = candidate
		} else if candidate.value > second {
			second = candidate.value
		}
	}
	gap := leader.value - second
	return EmotionResult{
		DominantEmotion: leader.name,
		DominantScore:   leader.value,
		ConfidenceGap:   gap,
		NonNeutralScore: 1 - scores.Neutral,
		IsAmbiguous:     gap < ambiguityThreshold,
	}, nil
}
