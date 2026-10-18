package main

import "fmt"

func main() {
	manager := NewTaskManager(EmotionProcessor{})
	inputs := []EmotionScores{
		{Happy: 0.65, Sad: 0.08, Angry: 0.04, Neutral: 0.20, Surprise: 0.03},
		{Happy: 0.05, Sad: 0.55, Angry: 0.10, Neutral: 0.20, Surprise: 0.10},
		{Happy: 0.40, Sad: 0.05, Angry: 0.05, Neutral: 0.40, Surprise: 0.10},
	}
	for _, input := range inputs {
		id, err := manager.CreateTask(input)
		if err != nil {
			fmt.Println("Create error:", err)
			continue
		}
		if err := manager.ProcessTask(id); err != nil {
			fmt.Println("Process error:", err)
			continue
		}
		task, err := manager.GetTask(id)
		if err != nil {
			fmt.Println("Get error:", err)
			continue
		}
		fmt.Printf("Task %d: %s | Dominant: %s | Score: %.2f | Gap: %.2f | Non-neutral: %.2f | Ambiguous: %t\n", task.ID, task.Status, task.Result.DominantEmotion, task.Result.DominantScore, task.Result.ConfidenceGap, task.Result.NonNeutralScore, task.Result.IsAmbiguous)
	}
}
