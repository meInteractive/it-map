package parser

import "testing"

func TestQueueActionTransitions(t *testing.T) {
	for _, status := range []string{"pending", "running", "failed", "completed", "cancelled"} {
		j := Job{Status: status}
		if allowsQueueAction(j, "retry") != (status == "failed") || allowsQueueAction(j, "cancel") != (status == "pending") {
			t.Fatal(status)
		}
		j.ReasonCode = "schedule_replaced"
		if allowsQueueAction(j, "retry") {
			t.Fatal("повтор заменённого задания")
		}
	}
}
