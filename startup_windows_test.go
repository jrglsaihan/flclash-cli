package main

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestLaunchPromptRetry(t *testing.T) {
	in := strings.NewReader("start\r\nfccli import \"C:\\我的 文件\\home.yaml\" home\r\nprofiles\r\nstart 1\r\nexit\r\n")
	var out bytes.Buffer
	var called [][]string
	err := launchPrompt(in, &out, func(args []string) error {
		called = append(called, args)
		if len(called) == 1 {
			return errors.New("simulated failure")
		}
		return nil
	})
	want := [][]string{{"start"}, {"import", `C:\我的 文件\home.yaml`, "home"}, {"profiles"}, {"start", "1"}}
	if err != nil || !reflect.DeepEqual(called, want) || !strings.Contains(out.String(), "simulated failure") || strings.Count(out.String(), "准备 > ") != 4 {
		t.Fatalf("dispatch %v, %v, %s", called, err, out.String())
	}
}

func TestLaunchPromptExit(t *testing.T) {
	for _, input := range []string{"", "exit\r\nstart", "  \nunknown\nversion\nquit\nstart"} {
		var out bytes.Buffer
		err := launchPrompt(strings.NewReader(input), &out, func([]string) error { t.Fatal("unexpected dispatch"); return nil })
		if err != nil || !strings.Contains(out.String(), "准备 > ") {
			t.Fatal(err, out.String())
		}
	}
}
