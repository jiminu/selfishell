package process

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
)

// Release lookups need only a VERSION file or a single tag. Bound the total
// output even when a server doesn't send Content-Length.
type metadataBuffer []byte

func (b *metadataBuffer) Write(data []byte) (int, error) {
	if len(*b)+len(data) > 1<<20 {
		return 0, fmt.Errorf("release metadata exceeds 1 MiB")
	}
	*b = append(*b, data...)
	return len(data), nil
}

// CurlMetadata fetches small release metadata without writing to disk.
func (p Process) CurlMetadata(ctx context.Context, url string, headers ...string) ([]byte, error) {
	args, err := p.curlPolicy("metadata")
	if err != nil {
		return nil, err
	}
	for _, header := range headers {
		args = append(args, "-H", header)
	}
	// curl cannot rewind stdout after a partial timeout. Its final transfer
	// size identifies exactly the bytes belonging to the successful attempt.
	args = append(args, "--write-out", "\n%{http_code} %{size_download}", url)
	var data metadataBuffer
	p.Out = &data
	code, err := p.Run(ctx, "curl", args...)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("curl exited %d for %s", code, url)
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil, fmt.Errorf("missing curl response statistics")
	}
	status, length, ok := bytes.Cut(data[end+1:], []byte(" "))
	size, err := strconv.Atoi(string(length))
	if !ok || err != nil || size < 0 || size > end {
		return nil, fmt.Errorf("invalid curl response size")
	}
	if string(status) != "000" && (len(status) != 3 || status[0] != '2') {
		return nil, fmt.Errorf("unexpected HTTP status %s", status)
	}
	return data[end-size : end], nil
}
