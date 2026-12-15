# lsfkit

`lsfkit` is a pure-Go command-line tool for submitting LSF jobs and collecting
statistics from their output files. It provides `run`, `batch`, and `array` for job submission and
`ostats` for reading LSF job notifications. This repository was developed with
substantial coding assistance from [OpenAI Codex](https://openai.com/codex) and
[Claude Code](https://claude.com/claude-code), which helped with
implementation, refactoring, tests, documentation, and benchmarking under
human direction and review.

## Install

Download a prebuilt Linux binary from the [latest GitHub
release](https://github.com/martinghunt/lsfkit/releases/latest). Releases are
available for Linux amd64 and arm64, with a SHA-256 checksum file for verifying
the downloaded archive.

After extracting the archive, place `lsfkit` somewhere on your `PATH`, then
check the installation:

```bash
lsfkit --version
```

`run` requires the LSF command-line client, including `bsub`. It uses `lsadmin`
to discover the LSF memory unit unless you provide `--memory-units` or set
`LSFKIT_LSF_MEMORY_UNITS` to `KB` or `MB`. The command-line option takes
precedence over the environment variable. `ostats` only reads local LSF output
files and does not require an LSF installation.

To update an installed release binary:

```bash
lsfkit update
lsfkit update --check
```

`update` verifies the downloaded archive against the published SHA-256
checksum before replacing the binary. It is available for the Linux release
platforms; a local `dev` build requires `--force` to update.

To build locally instead:

```bash
./build.sh
```

That builds for the current OS and architecture in `./build/`. This is useful
for local development and command-line testing on macOS. To cross-compile a
specific target, use `--os` and `--arch`; `./build.sh --all` builds the complete
test matrix. `./build.sh --release --version vX.Y.Z` creates the Linux release
archives and checksums.

## Usage

`lsfkit` has five commands:

- `lsfkit run`: submit an LSF job
- `lsfkit batch`: submit a small list of jobs with dependencies
- `lsfkit array`: submit an LSF job array from a file of commands
- `lsfkit ostats`: report statistics from LSF output files
- `lsfkit update`: update an installed Linux release binary

Use `lsfkit --help` for top-level help and `lsfkit COMMAND --help` for the
options of a command.

### Submit jobs with `run`

The basic form is:

```bash
lsfkit run [options] <memory-gb> <job-name> <command> [command-arguments...]
```

`memory-gb` is a non-negative decimal value in GB. Options must appear before
the positional arguments. Unless overridden with `--out` and `--err`, output is
written to `<job-name>.o` and `<job-name>.e`. Full job names and filenames are
passed to LSF unchanged.

Examples:

```bash
# Submit a one-thread job using 4 GB and the LSF memory unit reported by lsadmin.
lsfkit run 4 align aligner reads.fq

# Make the memory-unit choice explicit and choose a queue and log files.
lsfkit run --memory-units MB --queue long --out logs/align.o --err logs/align.e \
  8 align aligner reads.fq

# Inspect the bsub command without submitting anything.
lsfkit run --norun --memory-units MB 4 align aligner reads.fq

# Request four threads, temporary space, and a named resource token.
lsfkit run --memory-units MB --threads 4 --tmp-space 20 \
  --tokens-name license --tokens-number 1 \
  16 assemble assembler reads.fq

# Submit an array. INDEX in each command argument becomes $LSB_JOBINDEX.
lsfkit run --memory-units MB --start 1 --end 100 --array-limit 20 \
  2 map mapper reads_INDEX.fq

# Wait for other jobs. Names may be supplied repeatedly.
lsfkit run --memory-units MB --done prepare --done index --ended cleanup \
  4 analyse analysis input.dat
```

For an interactive shell, `run --interactive` invokes `bsub -Is` and replaces
the `lsfkit` process, so your terminal remains directly connected to the
interactive job until it exits. It does not create default output or error
files:

```bash
lsfkit run --interactive --memory-units MB 0.5 shell bash
```

### Submit dependent jobs with `batch`

Use `batch` for a small list of jobs where later jobs depend on earlier ones:

```bash
lsfkit batch jobs.txt
lsfkit batch --norun jobs.txt  # validate and preview without submitting
cat jobs.txt | lsfkit batch   # stdin; an explicit - also works
```

Each line has this format; memory is in GB, as with `run`:

```text
<name> <depends-on> <memory-gb> [run options] <command> [command-arguments...]
```

For example, `jobs.txt` could contain:

```text
# name  depends-on          memory  options and command
first   .                   4       --threads 4 --queue normal command1
second  first               2       --tmp-space 10 command2
third   first               2       --out third.log command3
fourth  second,third        8       --threads 8 command4
cleanup ended:fourth        1       cleanup-command
report  second,ended:third  2       report-command
```

Use `.` for no dependencies. Comma-separated names mean all listed jobs must
succeed (`--done`). Prefix an individual name with `ended:` to wait for it to
finish regardless of success (`--ended`); for several, use
`ended:second,ended:third`. Dependencies must reference earlier lines. Names
must be unique, cannot be `.`, and cannot contain whitespace, commas, or colons.
Blank lines and lines whose first non-whitespace character is `#` are ignored.
Each job must fit on one physical line.

After the first three fields, leading options use the same parser and defaults
as `run`, including `--threads`, `--tmp-space`, `--out`, `--err`, `--queue`,
`--memory-units`, token options, and array options. Command flags stay with the
command. Explicit `--done` and `--ended` options add dependencies on external
jobs; use the dependency column for jobs in this file. Interactive jobs and
per-line `--norun` are rejected; use `batch --norun` to preview the entire list.

Single/double quotes and backslash escapes group arguments as on a shell
command line. No variables, substitutions, or globs are expanded on the
submission host. For shell operations, explicitly invoke a shell, for example:

```text
prepare . 1 sh -c 'printf "%s\n" "hello world" > result.txt'
```

The entire list is validated before any job is submitted. Submissions happen
in file order and use returned job IDs for dependencies, so other jobs with
the same LSF names do not affect the chain. Each submitted job's name and ID
are printed. If submission fails, `batch` stops, reports the failed line and
number already submitted, and leaves those jobs submitted. Preview output
shows dependencies by name because no job IDs have been allocated.

### Submit command files with `array`

Use `array` when each line of a shared file is a shell command to run in a
separate LSF array element:

```bash
lsfkit array [options] <memory-gb> <job-name> <commands-file>
```

The first line is run by array element 1, the second by element 2, and so on.
The commands file and the `lsfkit` binary used to submit it must be accessible
on the execution hosts for the lifetime of the array. Empty or whitespace-only
lines are rejected.

```bash
# commands.txt contains one command per line, such as: foo > bar
lsfkit array --memory-units MB --array-limit 20 2 map commands.txt

# -o and -e are prefixes for array logs, so the two directories can differ.
lsfkit array --memory-units MB -o logs/out/map -e logs/err/map \
  2 map commands.txt
# Creates logs/out/map.1.o and logs/err/map.1.e for the first array element.
```

Without `-o` or `-e`, logs use the job name as their prefix, for example
`map.1.o` and `map.1.e`. Commands are interpreted by `sh -c`, so ordinary
shell syntax such as quotes, pipes, and redirection works. Commands must each
fit on one physical line. Each array element writes its selected line to its
standard-output log before running it.

To run only some lines, for example to rerun failed elements, give their
indices with `--indices` or `--indices-file`. Indices are line numbers in the
commands file, using the same form as an LSF array: single numbers and
inclusive ranges, such as `1,2,3,5-10`.

```bash
lsfkit array --memory-units MB --indices 3,17,40-45 2 map commands.txt

# failed.txt lists indices or ranges separated by commas, spaces, or newlines.
# Lines starting with # are ignored.
lsfkit array --memory-units MB --indices-file failed.txt 2 map commands.txt
```

Each element keeps its original index, so it runs the same command line and
writes to the same `map.N.o` and `map.N.e` logs. LSF appends to existing logs,
and `ostats` reports each run as a separate notification. Duplicate indices are
removed and consecutive ones merged into ranges. Every index must be between 1
and the number of lines in the commands file. The two options cannot be used
together.

### Read output statistics with `ostats`

`ostats` reads the LSF notification blocks in one or more output files and
writes an aligned table by default. Time columns are rounded to two decimal places.
By default it reports the one-based `number_in_file`, exit code, CPU time,
wall-clock time, peak memory, requested memory, and source filename.

```bash
# Report the standard columns in hours.
lsfkit ostats align.o assemble.o

# Use minutes and include every available column.
lsfkit ostats --time-units m --all-columns *.o

# Show only failed jobs.
lsfkit ostats --fails *.o

# Retain a placeholder row for output files with no LSF notification.
lsfkit ostats --include-no-data *.o   # or -n

# Summarize exit codes instead of printing one row per job. --fails is
# ignored here: the summary always covers every exit code.
lsfkit ostats --summary *.o

# Write tab-separated output to a file.
lsfkit ostats --outfmt tsv --outfile job-stats.tsv *.o

# Show fields down the left-hand side.
lsfkit ostats --outfmt ttable align.o

# Write structured JSON.
lsfkit ostats --outfmt json *.o
```

`--outfmt` accepts `json`, `table` (the default), `tsv`, `ttable`, or `ttsv`,
including with `--summary`. `table` and `tsv` have a header row; `ttable` and
`ttsv` transpose those rows so field names appear in the first column, with
`filename` first for job statistics. JSON is
an array of objects with the selected columns as keys, numeric statistics as
numbers, and missing statistics as `null`. Summary objects contain `exit_code`
and `count`; `No_data` identifies files or notifications without usable data.

`--time-units` (`-t`) accepts `s`, `m`, or `h` and defaults to `h`. `--all-columns`
also includes process and thread counts, timestamps, execution host, user,
working directory, and job name. `ostats` safely handles output files whose
last LSF notification is incomplete, including files to which a later rerun
has appended another notification. By default files without usable LSF job data
are omitted from tabular output; use `--include-no-data` to emit a row whose
statistic columns are `*` for each such file. `number_in_file` identifies the
one-based LSF notification position within its source file.
