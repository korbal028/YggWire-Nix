package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

func download(ctx context.Context, client *http.Client, progress func(string)) ([]byte, error) {
	return downloadVerified(ctx, client, []string{URL, OfficialURL}, func(data []byte) error {
		_, _, err := Extract(data)
		return err
	}, progress)
}

// Verify each complete response before accepting it or moving to another source.
// In particular, an HTML error page or a repacked archive is never a usable DLL.
func downloadVerified(ctx context.Context, client *http.Client, sources []string, verify func([]byte) error, progress func(string)) ([]byte, error) {
	var failures []error
	for _, source := range sources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		progress("Загрузка Wintun: " + source)
		data, err := downloadFrom(ctx, client, source)
		if err == nil {
			err = verify(data)
		}
		if err == nil {
			return data, nil
		}
		failures = append(failures, fmt.Errorf("%s: %w", source, err))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("не удалось скачать Wintun: %w", errors.Join(failures...))
}

func downloadFrom(ctx context.Context, client *http.Client, source string) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, MaxArchive+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxArchive {
		return nil, fmt.Errorf("архив Wintun слишком большой")
	}
	return data, nil
}
