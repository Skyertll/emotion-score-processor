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
	Happy    float64 `json:"happy"`
	Sad      float64 `json:"sad"`
	Angry    float64 `json:"angry"`
	Neutral  float64 `json:"neutral"`
	Surprise float64 `json:"surprise"`
	Fear     float64 `json:"fear"`
	Disgust  float64 `json:"disgust"`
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
