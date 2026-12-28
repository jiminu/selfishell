package process

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (p Process) curlPolicy(mode string) ([]string, error) {
	env := p.Environment()
	connect := env.Default("SELFISHELL_CURL_CONNECT_TIMEOUT", "10")
	limit := env.Default("SELFISHELL_CURL_LOW_SPEED_LIMIT", "1024")
	duration := env.Default("SELFISHELL_CURL_LOW_SPEED_TIME", "30")
	maximum := env.Default("SELFISHELL_CURL_METADATA_MAX_TIME", "15")
	for _, value := range []string{connect, limit, duration, maximum} {
		if strings.TrimLeft(value, "0") == "" || strings.IndexFunc(value, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return nil, fmt.Errorf("Selfishell curl timeout and speed settings must be positive integers.")
		}
	}
	// Override even a user's .curlrc retry count. curl 8.14.1 can turn a
	// truncated transfer into a successful exit when built-in retries are on.
	policy := []string{"-fsSL", "--connect-timeout", connect, "--speed-limit", limit, "--speed-time", duration, "--retry", "0"}
	switch mode {
	case "metadata":
		policy = append(policy, "--max-time", maximum)
	case "transfer":
	default:
		return nil, fmt.Errorf("Unknown Selfishell curl mode: %s", mode)
	}
	return policy, nil
}

// Curl stages stdout so callers never consume partial data, including scripts.
func (p Process) Curl(ctx context.Context, mode string, args ...string) (int, error) {
	policy, err := p.curlPolicy(mode)
	if err != nil {
		return 2, err
	}
	args, output := curlOutput(args)
	if output != "-" {
		_, code, err := p.curlAttempts(ctx, policy, append(args, "-o", output), false)
		return code, err
	}
	file, err := os.CreateTemp("", "selfishell-curl.")
	if err != nil {
		return 1, err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	_, code, err := p.curlAttempts(ctx, policy, append(args, "-o", file.Name()), false)
	if err != nil || code != 0 || p.Out == nil {
		return code, err
	}
	if _, err := io.Copy(p.Out, file); err != nil {
		return 1, err
	}
	return 0, nil
}

// Selfishell downloads one URL per invocation. Separate its output option so
// an explicit "-o -" uses the same staging as the default stdout destination.
func curlOutput(args []string) ([]string, string) {
	for i, arg := range args {
		switch {
		case (arg == "-o" || arg == "--output") && i+1 < len(args):
			return slices.Delete(slices.Clone(args), i, i+2), args[i+1]
		case strings.HasPrefix(arg, "-o") && len(arg) > 2:
			return slices.Delete(slices.Clone(args), i, i+1), arg[2:]
		case strings.HasPrefix(arg, "--output="):
			return slices.Delete(slices.Clone(args), i, i+1), strings.TrimPrefix(arg, "--output=")
		}
	}
	return args, "-"
}

// Each invocation gets its own stdout buffer. For file downloads it contains
// only curl's status line. For release metadata it also holds the decoded body.
func (p Process) curlAttempts(ctx context.Context, policy, args []string, memory bool) ([]byte, int, error) {
	policy = append(policy, "--write-out", `\n%{http_code} %header{retry-after}`)
	policy = append(policy, args...)

	needsInput := slices.Contains(args, "@-")
	var input io.ReadSeeker
	var offset int64
	if needsInput {
		input, offset = seekableInput(p.In)
	}
	canReplay := !needsInput || input != nil

	compact := p.Progress != nil && p.Progress.Compact() && !p.Foreground
	if compact {
		out, stderr := p.Progress.Streams()
		if p.Out == out && p.Err == stderr {
			p.Progress.Resume()
		}
	}
	deadline := time.Now().Add(time.Minute)
	for attempt := 0; ; attempt++ {
		var response metadataBuffer
		var diagnostics outputTail
		child := p
		child.Out, child.Err = &response, &diagnostics
		code, err := child.Run(ctx, "curl", policy...)
		body, status, after := curlResponse(response)
		if err == nil && code == 0 {
			switch {
			case status >= 400 && status < 600:
				code = 22
			case memory && (body == nil || (status != 0 && status/100 != 2)):
				return nil, 1, fmt.Errorf("invalid curl metadata response")
			default:
				return body, 0, nil
			}
		}
		delay := retryDelay(code, status, attempt, after)
		if err != nil || !canReplay || delay == 0 || !time.Now().Add(delay).Before(deadline) {
			if compact {
				p.Progress.Pause()
			}
			if p.Err != nil && len(diagnostics.data) > 0 {
				_, _ = p.Err.Write(diagnostics.data)
			}
			return nil, code, err
		}
		select {
		case <-ctx.Done():
			return nil, 130, ctx.Err()
		case <-time.After(delay):
		}
		if input != nil {
			if _, err := input.Seek(offset, io.SeekStart); err != nil {
				return nil, 1, err
			}
		}
	}
}

// Save the position of the dependency updater's private header for retries.
// A pipe may implement io.ReadSeeker but fail the seek.
func seekableInput(r io.Reader) (io.ReadSeeker, int64) {
	if input, ok := r.(io.ReadSeeker); ok {
		if pos, err := input.Seek(0, io.SeekCurrent); err == nil {
			return input, pos
		}
	}
	return nil, 0
}

func curlResponse(data []byte) (body []byte, status int, after string) {
	end := bytes.LastIndexByte(data, '\n')
	if end >= 0 {
		body = data[:end]
	}
	raw, after, _ := strings.Cut(string(data[end+1:]), " ")
	status, err := strconv.Atoi(raw)
	if err != nil || len(raw) != 3 {
		status = -1
	}
	return body, status, after
}

// Keep the retry policy in sync with install.sh. Never retry a partial file
// (curl exit 18), even if the prefix looks like a valid version.
func retryDelay(code, status, attempt int, after string) time.Duration {
	if attempt >= 3 {
		return 0
	}
	switch code {
	case 5, 6, 28: // Proxy or host lookup failure, or timeout.
	case 22:
		if !slices.Contains([]int{408, 429, 500, 502, 503, 504}, status) {
			return 0
		}
	default:
		return 0
	}
	delay := time.Second << attempt
	if seconds, err := strconv.ParseUint(after, 10, 64); err == nil || errors.Is(err, strconv.ErrRange) {
		if seconds >= 60 {
			return 0
		}
		delay = max(delay, time.Duration(seconds)*time.Second)
	} else if when, err := time.Parse(time.RFC1123, after); err == nil {
		delay = max(delay, time.Until(when))
	}
	return delay
}
