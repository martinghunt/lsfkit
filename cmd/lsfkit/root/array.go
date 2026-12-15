package root

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

func newArrayCommand() *cobra.Command {
	options := submissionOptions{}
	var indicesList, indicesFile string
	command := &cobra.Command{
		Use:   "array [options] <memory-gb> <name> <commands-file>",
		Short: "Submit an LSF job array from a file of commands",
		Args:  cobra.ExactArgs(3),
		RunE: func(cmd *cobra.Command, args []string) error {
			memory, err := parseMemory(args[0])
			if err != nil {
				return err
			}
			commandsFile, count, err := validateCommandsFile(args[2])
			if err != nil {
				return err
			}
			indices, err := selectedIndices(cmd, indicesList, indicesFile, count)
			if err != nil {
				return err
			}
			executable, err := os.Executable()
			if err != nil {
				return fmt.Errorf("get lsfkit executable path: %w", err)
			}

			job := options.job(memory, args[1], []string{executable, "array-task", commandsFile})
			job.ArrayStart = 1
			job.ArrayEnd = count
			if indices != nil {
				job.ArrayStart = indices[0]
				job.ArrayEnd = indices[len(indices)-1]
				job.ArrayIndices = formatIndices(indices)
			}
			job.ArrayOut = arrayLogName(options.out, args[1], "o")
			job.ArrayErr = arrayLogName(options.err, args[1], "e")
			job.DisableIndexReplacement = true
			return submitJob(cmd, job, options.norun)
		},
	}
	addSubmissionFlags(command, &options, true)
	command.Flags().StringVar(&indicesList, "indices", "", "only run these lines, e.g. 1,2,3,5-10")
	command.Flags().StringVar(&indicesFile, "indices-file", "", "only run lines listed in this file (numbers or ranges, separated by commas or whitespace)")
	command.MarkFlagsMutuallyExclusive("indices", "indices-file")
	command.Flags().SetInterspersed(false)
	return command
}

func newArrayTaskCommand() *cobra.Command {
	command := &cobra.Command{
		Use:    "array-task <commands-file>",
		Hidden: true,
		Args:   cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			index, err := strconv.Atoi(os.Getenv("LSB_JOBINDEX"))
			if err != nil || index < 1 {
				return fmt.Errorf("array task requires a positive LSB_JOBINDEX")
			}
			line, err := commandLine(args[0], index)
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "lsfkit array: line %d: %s\n", index, line)

			child := exec.Command("sh", "-c", line)
			child.Stdin = os.Stdin
			child.Stdout = cmd.OutOrStdout()
			child.Stderr = cmd.ErrOrStderr()
			if err := child.Run(); err != nil {
				return fmt.Errorf("array command at line %d: %w", index, err)
			}
			return nil
		},
	}
	return command
}

func arrayLogName(prefix, name, extension string) string {
	if prefix == "" {
		prefix = name
	}
	return prefix + ".%I." + extension
}

func validateCommandsFile(filename string) (string, int, error) {
	absFilename, err := filepath.Abs(filename)
	if err != nil {
		return "", 0, fmt.Errorf("get absolute commands-file path: %w", err)
	}
	info, err := os.Stat(absFilename)
	if err != nil {
		return "", 0, fmt.Errorf("stat commands file: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", 0, fmt.Errorf("commands file is not a regular file: %s", filename)
	}
	file, err := os.Open(absFilename)
	if err != nil {
		return "", 0, fmt.Errorf("open commands file: %w", err)
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	lineNumber := 0
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			lineNumber++
			if strings.TrimSpace(line) == "" {
				return "", 0, fmt.Errorf("commands file contains an empty line at line %d", lineNumber)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", 0, fmt.Errorf("read commands file: %w", err)
		}
	}
	if lineNumber == 0 {
		return "", 0, fmt.Errorf("commands file is empty")
	}
	return absFilename, lineNumber, nil
}

func commandLine(filename string, wanted int) (string, error) {
	file, err := os.Open(filename)
	if err != nil {
		return "", fmt.Errorf("open commands file: %w", err)
	}
	defer file.Close()

	reader := bufio.NewReader(file)
	for lineNumber := 1; ; lineNumber++ {
		line, err := reader.ReadString('\n')
		if lineNumber == wanted {
			line = strings.TrimSuffix(line, "\n")
			if strings.TrimSpace(line) == "" {
				return "", fmt.Errorf("no command at line %d in %s", wanted, filename)
			}
			return line, nil
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("read commands file: %w", err)
		}
	}
	return "", fmt.Errorf("no command at line %d in %s", wanted, filename)
}

// selectedIndices returns the sorted, unique array indices chosen with
// --indices or --indices-file, or nil when every line should run.
func selectedIndices(cmd *cobra.Command, list, filename string, count int) ([]int, error) {
	var spec string
	switch {
	case cmd.Flags().Changed("indices"):
		spec = list
	case cmd.Flags().Changed("indices-file"):
		data, err := os.ReadFile(filename)
		if err != nil {
			return nil, fmt.Errorf("read indices file: %w", err)
		}
		spec = string(data)
	default:
		return nil, nil
	}
	return parseIndices(spec, count)
}

// parseIndices parses a list of one-based indices and inclusive ranges, such
// as "1,2,3,5-10", separated by commas or whitespace. Lines starting with #
// are ignored. Every index must be between 1 and count.
func parseIndices(spec string, count int) ([]int, error) {
	seen := map[int]bool{}
	for _, line := range strings.Split(spec, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		fields := strings.FieldsFunc(line, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == '\r'
		})
		for _, field := range fields {
			first, last, err := parseIndexRange(field)
			if err != nil {
				return nil, err
			}
			if first < 1 || last > count {
				return nil, fmt.Errorf("index %q outside commands file lines 1-%d", field, count)
			}
			for index := first; index <= last; index++ {
				seen[index] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no array indices given")
	}
	indices := make([]int, 0, len(seen))
	for index := range seen {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	return indices, nil
}

func parseIndexRange(field string) (int, int, error) {
	startText, endText, isRange := strings.Cut(field, "-")
	start, err := strconv.Atoi(startText)
	if err != nil || startText == "" || startText[0] == '+' {
		return 0, 0, fmt.Errorf("invalid array index %q", field)
	}
	if !isRange {
		return start, start, nil
	}
	end, err := strconv.Atoi(endText)
	if err != nil || endText == "" || endText[0] == '+' || end < start {
		return 0, 0, fmt.Errorf("invalid array index range %q", field)
	}
	return start, end, nil
}

// formatIndices writes sorted, unique indices as an LSF index list, merging
// consecutive indices into ranges to keep the job name short.
func formatIndices(indices []int) string {
	parts := make([]string, 0, len(indices))
	for i := 0; i < len(indices); {
		j := i
		for j+1 < len(indices) && indices[j+1] == indices[j]+1 {
			j++
		}
		if j == i {
			parts = append(parts, strconv.Itoa(indices[i]))
		} else {
			parts = append(parts, strconv.Itoa(indices[i])+"-"+strconv.Itoa(indices[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}
