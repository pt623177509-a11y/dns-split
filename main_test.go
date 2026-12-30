package main

import (
	"os"
	"testing"
)

func TestParsePins(t *testing.T) {
	got, err := parsePins("114.114.114.114, 8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "114.114.114.114" || got[1] != "8.8.8.8" {
		t.Fatalf("parsePins = %v", got)
	}
	for _, bad := range []string{"", " , ", "114.114.114.114,not-an-ip"} {
		if _, err := parsePins(bad); err == nil {
			t.Fatalf("parsePins(%q) 应当报错", bad)
		}
	}
}

func TestIsPinned(t *testing.T) {
	want := []string{"114.114.114.114", "8.8.8.8"}
	if !isPinned([]string{"114.114.114.114", "8.8.8.8"}, want) {
		t.Fatal("应判定为已固定")
	}
	for _, ips := range [][]string{
		nil,
		{"114.114.114.114"},
		{"127.0.0.1"},
		{"8.8.8.8", "114.114.114.114"},
		{"114.114.114.114", "8.8.8.8", "223.5.5.5"},
	} {
		if isPinned(ips, want) {
			t.Fatalf("isPinned(%v) 应为 false", ips)
		}
	}
}

func TestReadIntervalFile(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/interval.conf"
	if got := readIntervalFile(path); got != defaultInterval {
		t.Fatalf("缺失文件应为默认 %d，得到 %d", defaultInterval, got)
	}
	for text, want := range map[string]int{"5\n": 5, " 12 # 秒 ": 12, "0": defaultInterval, "999": defaultInterval, "abc": defaultInterval} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readIntervalFile(path); got != want {
			t.Fatalf("%q: 期望 %d，得到 %d", text, want, got)
		}
	}
}
