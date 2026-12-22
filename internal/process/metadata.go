package process

import (
	"context"
	"fmt"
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
	policy, err := p.curlPolicy("metadata")
	if err != nil {
		return nil, err
	}
	var args []string
	for _, header := range headers {
		args = append(args, "-H", header)
	}
	data, code, err := p.curlAttempts(ctx, policy, append(args, url), true)
	if err != nil {
		return nil, err
	}
	if code != 0 {
		return nil, fmt.Errorf("curl exited %d for %s", code, url)
	}
	return data, nil
}
