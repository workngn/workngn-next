package providers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleTask() Task {
	return Task{
		TicketID: "WNG-3", Title: "Write a reminder", Description: "Keep it short.",
		AgentID: "A-2", AgentName: "Alex", AgentRole: "Coordinator", Instructions: "Use a friendly tone.",
		Messages: []TaskMessage{{ID: "M-1", Body: "The meeting starts at noon."}},
	}
}

func TestPersonalTask(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	data := filepath.Join(root, "personal")
	if err := os.Mkdir(data, 0700); err != nil {
		t.Fatal(err)
	}
	c := Codex{Binary: filepath.Join(root, "fake"), Home: filepath.Join(root, "codex")}
	if err := c.Init(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.Binary, []byte(simulator), 0700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	testcase(t, c, "task")
	task := sampleTask()
	preview, err := c.PrepareTask(ctx, task)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"TicketID":"WNG-3","Title":"Write a reminder","Description":"Keep it short.","AgentID":"A-2","AgentName":"Alex","AgentRole":"Coordinator","Instructions":"Use a friendly tone.","Messages":[{"ID":"M-1","Body":"The meeting starts at noon."}],"Feedback":"","PreviousResult":""}`
	if preview.Prompt != want || !preview.Ready || !strings.Contains(preview.Instructions, "plain text") {
		t.Fatal("unexpected disclosure")
	}
	encoded, _ := json.Marshal(preview.Prompt)
	if err := os.WriteFile(filepath.Join(c.Home, "expected"), encoded, 0600); err != nil {
		t.Fatal(err)
	}
	consent := Consent{Approved: true, Scope: preview.Scope}
	if _, err = c.GenerateTask(ctx, task, Consent{Scope: preview.Scope}); !errors.Is(err, errConsent) {
		t.Fatal("missing approval")
	}
	for _, mutate := range []func(*Task){
		func(v *Task) { v.AgentID = "A-3" },
		func(v *Task) { v.Instructions += " Include a joke." },
		func(v *Task) { v.Messages[0].Body = "Actually, one." },
		func(v *Task) { v.Messages = nil },
		func(v *Task) { v.Feedback = "Shorter"; v.PreviousResult = "First draft" },
	} {
		changed := sampleTask()
		mutate(&changed)
		if _, err = c.GenerateTask(ctx, changed, consent); !errors.Is(err, errConsent) {
			t.Fatal("reused approval for different task")
		}
	}
	if _, err = c.Generate(ctx, Brief{task.TicketID, task.Title, task.Description}, consent); !errors.Is(err, errConsent) {
		t.Fatal("reused approval for a brief")
	}
	if _, err = os.Stat(filepath.Join(c.Home, "called")); !os.IsNotExist(err) {
		t.Fatal("unapproved turn")
	}
	result, err := c.GenerateTask(ctx, task, consent)
	if err != nil || result != "Reminder: our meeting starts at noon." {
		t.Fatal("missing task answer", err)
	}
}

func TestTaskRevisions(t *testing.T) {
	c := fixture(t)
	task := sampleTask()
	task.Messages = nil
	task.PreviousResult = "First draft."
	task.Feedback = "Be concise."
	ctx := t.Context()
	p, err := c.PrepareTask(ctx, task)
	if err != nil || !strings.Contains(p.Prompt, `"Messages":[],"Feedback":"Be concise.","PreviousResult":"First draft."`) {
		t.Fatal("missing revision context", err)
	}
	consent := Consent{Approved: true, Scope: p.Scope}
	task.Feedback = "Write a longer answer."
	if _, err = c.GenerateTask(ctx, task, consent); !errors.Is(err, errConsent) {
		t.Fatal("stale feedback")
	}
	task.Feedback = "Be concise."
	for _, mode := range []string{"changed", "api", "tool", "longtask", "controltask"} {
		testcase(t, c, mode)
		if answer, err := c.GenerateTask(ctx, task, consent); err == nil || answer != "" {
			t.Fatal("unsafe result", mode)
		}
	}
}

func TestRejectHiddenTaskData(t *testing.T) {
	c := fixture(t)
	for _, mutate := range []func(*Task){
		func(v *Task) { v.TicketID = "bad" },
		func(v *Task) { v.AgentID = "A-0" },
		func(v *Task) { v.AgentName = "" },
		func(v *Task) { v.AgentRole = "role\nname" },
		func(v *Task) { v.Messages[0].Body = "\xff" },
		func(v *Task) { v.Messages = append(v.Messages, v.Messages[0]) },
		func(v *Task) { v.Messages[0].ID = "channel" },
		func(v *Task) {
			v.Messages[0].Body = strings.Repeat("<", 16000)
			v.Instructions = strings.Repeat(">", 8000)
		},
		func(v *Task) { v.Feedback = "Unpaired" },
		func(v *Task) { v.PreviousResult = "Unpaired" },
	} {
		task := sampleTask()
		mutate(&task)
		if _, err := c.PrepareTask(t.Context(), task); !errors.Is(err, errConsent) {
			t.Fatal("malformed task accepted", err)
		}
	}
}
