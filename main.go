package main

import "fmt"

func main() {
	manager := NewTaskManager(EmotionProcessor{})
	if err := manager.StartWorkers(3, 5); err != nil {
		panic(err)
	}
	inputs := []EmotionScores{
		{Happy: 0.65, Sad: 0.08, Angry: 0.04, Neutral: 0.20, Surprise: 0.03},
		{Happy: 0.05, Sad: 0.55, Angry: 0.10, Neutral: 0.20, Surprise: 0.10},
		{Happy: 0.40, Sad: 0.05, Angry: 0.05, Neutral: 0.40, Surprise: 0.10},
	}
	var ids []int
	for _, input := range inputs {
		id, err := manager.CreateAndSubmit(input)
		if err != nil {
			fmt.Println("Submit error:", err)
			continue
		}
		ids = append(ids, id)
		fmt.Printf("Task %d accepted for asynchronous processing\n", id)
	}
	manager.Shutdown() // finishes ALL accepted tasks before returning
	for _, id := range ids {
		task, err := manager.GetTask(id)
		if err != nil {
			fmt.Println("Get error:", err)
			continue
		}
		if task.Result == nil {
			fmt.Printf("Task %d: %s (%s)\n", id, task.Status, task.Error)
			continue
		}
		fmt.Printf("Task %d: %s | Dominant: %s | Score: %.2f | Gap: %.2f | Non-neutral: %.2f | Ambiguous: %t\n",
			task.ID, task.Status, task.Result.DominantEmotion, task.Result.DominantScore,
			task.Result.ConfidenceGap, task.Result.NonNeutralScore, task.Result.IsAmbiguous)
	}
}
