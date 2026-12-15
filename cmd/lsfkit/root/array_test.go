package root

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseIndices(t *testing.T) {
	tests := []struct {
		spec string
		want []int
	}{
		{"3", []int{3}},
		{"1,2,3,5-7", []int{1, 2, 3, 5, 6, 7}},
		{"7,1-2,2,6", []int{1, 2, 6, 7}},
		{"4-4", []int{4}},
		{"1\n3 5\t6\r\n# comment 8\n\n2,", []int{1, 2, 3, 5, 6}},
	}
	for _, test := range tests {
		got, err := parseIndices(test.spec, 10)
		if err != nil {
			t.Errorf("parseIndices(%q): %v", test.spec, err)
			continue
		}
		if !reflect.DeepEqual(got, test.want) {
			t.Errorf("parseIndices(%q) = %v, want %v", test.spec, got, test.want)
		}
	}
}

func TestParseIndicesRejectsBadInput(t *testing.T) {
	for _, spec := range []string{"", " , ", "# only a comment", "0", "11", "9-11", "a", "1-", "-3", "5-3", "1-2-3", "+2", "2-+3", "1.5"} {
		if _, err := parseIndices(spec, 10); err == nil {
			t.Errorf("parseIndices(%q) succeeded, want error", spec)
		}
	}
}

func TestFormatIndices(t *testing.T) {
	tests := map[string][]int{
		"1":          {1},
		"1-3":        {1, 2, 3},
		"1-3,5,7-10": {1, 2, 3, 5, 7, 8, 9, 10},
		"2,4,6":      {2, 4, 6},
		"1,3-4,99":   {1, 3, 4, 99},
	}
	for want, indices := range tests {
		if got := formatIndices(indices); got != want {
			t.Errorf("formatIndices(%v) = %q, want %q", indices, got, want)
		}
	}
}

func writeCommands(t *testing.T, lines int) string {
	t.Helper()
	commands := filepath.Join(t.TempDir(), "commands.txt")
	content := strings.Repeat("echo hello\n", lines)
	if err := os.WriteFile(commands, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return commands
}

func TestArrayNorunWithIndices(t *testing.T) {
	commands := writeCommands(t, 20)
	output, err := executeCommand(t, "array", "--norun", "--memory-units", "MB",
		"--array-limit", "5", "--indices", "12,1,2,3,5-10,3", "1", "map", commands)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "-J 'map[1-3,5-10,12]%5'") {
		t.Fatalf("wrong array indices:\n%s", output)
	}
}

func TestArrayNorunWithIndicesFile(t *testing.T) {
	commands := writeCommands(t, 20)
	indices := filepath.Join(t.TempDir(), "failed.txt")
	if err := os.WriteFile(indices, []byte("# failed\n4\n17\n5\n18-20\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	output, err := executeCommand(t, "array", "--norun", "--memory-units", "MB",
		"--indices-file", indices, "1", "map", commands)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "-J 'map[4-5,17-20]%100'") {
		t.Fatalf("wrong array indices:\n%s", output)
	}
}

func TestArrayRejectsIndexBeyondCommandsFile(t *testing.T) {
	commands := writeCommands(t, 3)
	_, err := executeCommand(t, "array", "--norun", "--memory-units", "MB",
		"--indices", "2,4", "1", "map", commands)
	if err == nil || !strings.Contains(err.Error(), "outside commands file lines 1-3") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestArrayRejectsBothIndexOptions(t *testing.T) {
	commands := writeCommands(t, 3)
	_, err := executeCommand(t, "array", "--norun", "--memory-units", "MB",
		"--indices", "2", "--indices-file", commands, "1", "map", commands)
	if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
		t.Fatalf("unexpected error: %v", err)
	}
}
