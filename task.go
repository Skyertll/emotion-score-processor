package main

type TaskStatus string

const (
	StatusPending    TaskStatus = "Pending"
	StatusQueued     TaskStatus = "Queued"
	StatusProcessing TaskStatus = "Processing"
	StatusCompleted  TaskStatus = "Completed"
	StatusFailed     TaskStatus = "Failed"
)

type EmotionScores struct {
	Happy    float64
	Sad      float64
	Angry    float64
	Neutral  float64
	Surprise float64
	Fear     float64
	Disgust  float64
}

type EmotionResult struct {
	DominantEmotion string
	DominantScore   float64
	ConfidenceGap   float64
	NonNeutralScore float64
	IsAmbiguous     bool
}

type Task struct {
	ID     int
	Input  EmotionScores
	Status TaskStatus
	Result *EmotionResult
	Error  string // Nonempty only for asynchronously failed tasks.
}
