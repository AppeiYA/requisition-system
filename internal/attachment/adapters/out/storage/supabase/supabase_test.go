package supabase_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/AppeiYA/requisition-system/internal/attachment/adapters/out/storage"
	supabaseadapter "github.com/AppeiYA/requisition-system/internal/attachment/adapters/out/storage/supabase"
	attachmentout "github.com/AppeiYA/requisition-system/internal/attachment/ports/out"
)

const (
	fakeBucket   = "attachments"
	s3PathPrefix = "/storage/v1/s3/"
)

type fakeObject struct {
	body        []byte
	contentType string
	checksum    string
	modified    time.Time
}

type fakeSupabaseS3 struct {
	mu            sync.Mutex
	objects       map[string]fakeObject
	lastPutHeader http.Header
}

func newFakeSupabaseS3() *fakeSupabaseS3 {
	return &fakeSupabaseS3{objects: make(map[string]fakeObject)}
}

func (f *fakeSupabaseS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	prefix := s3PathPrefix + fakeBucket + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		http.NotFound(w, r)
		return
	}
	key := strings.TrimPrefix(r.URL.Path, prefix)

	f.mu.Lock()
	defer f.mu.Unlock()

	switch r.Method {
	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		f.lastPutHeader = r.Header.Clone()
		f.objects[key] = fakeObject{
			body:        body,
			contentType: r.Header.Get("Content-Type"),
			checksum:    r.Header.Get("X-Amz-Meta-Attachment-Checksum"),
			modified:    time.Now().UTC(),
		}
		w.WriteHeader(http.StatusOK)
	case http.MethodHead, http.MethodGet:
		object, ok := f.objects[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", object.contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(object.body)))
		w.Header().Set("Last-Modified", object.modified.Format(http.TimeFormat))
		if object.checksum != "" {
			w.Header().Set("X-Amz-Meta-Attachment-Checksum", object.checksum)
		}
		if disposition := r.URL.Query().Get("response-content-disposition"); disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(object.body)
		}
	case http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "unsupported method", http.StatusMethodNotAllowed)
	}
}

func newTestStorage(t *testing.T) attachmentout.FileStorage {
	t.Helper()
	server := httptest.NewServer(newFakeSupabaseS3())
	t.Cleanup(server.Close)

	store, err := supabaseadapter.New(supabaseadapter.Options{
		Endpoint:        server.URL + "/storage/v1/s3",
		Bucket:          fakeBucket,
		Region:          "eu-west-1",
		AccessKeyID:     "test-access-key",
		SecretAccessKey: "test-secret-key",
		ForcePathStyle:  true,
	})
	require.NoError(t, err)
	return store
}

func TestSupabaseStorageContract(t *testing.T) {
	storage.RunContract(t, newTestStorage)
}

func TestSupabaseSignedURLUsesStoragePath(t *testing.T) {
	server := httptest.NewServer(newFakeSupabaseS3())
	t.Cleanup(server.Close)
	store, err := supabaseadapter.New(supabaseadapter.Options{
		Endpoint:        server.URL + "/storage/v1/s3",
		Bucket:          fakeBucket,
		Region:          "eu-west-1",
		AccessKeyID:     "test-access-key",
		SecretAccessKey: "test-secret-key",
		ForcePathStyle:  true,
	})
	require.NoError(t, err)

	ctx := context.Background()
	const key = "requisition/req-0123456789abcdef/att-0123456789abcdef"
	payload := []byte("supabase attachment")
	_, err = store.Put(ctx, key, bytes.NewReader(payload), attachmentout.PutOptions{
		ContentType: "application/pdf",
	})
	require.NoError(t, err)

	location, expiresAt, err := store.SignedURL(ctx, key, 5*time.Minute, "quote.pdf")
	require.NoError(t, err)
	require.Contains(t, location, s3PathPrefix+fakeBucket+"/"+key)
	require.Contains(t, location, "X-Amz-Signature=")
	require.WithinDuration(t, time.Now().Add(5*time.Minute), expiresAt, 10*time.Second)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	require.NoError(t, err)
	response, err := server.Client().Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	require.Contains(t, response.Header.Get("Content-Disposition"), `filename="quote.pdf"`)
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	require.Equal(t, payload, body)
}

func TestSupabasePutOmitsSDKChecksumHeaders(t *testing.T) {
	fake := newFakeSupabaseS3()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)

	store, err := supabaseadapter.New(supabaseadapter.Options{
		Endpoint:        server.URL + "/storage/v1/s3",
		Bucket:          fakeBucket,
		Region:          "eu-west-1",
		AccessKeyID:     "test-access-key",
		SecretAccessKey: "test-secret-key",
		ForcePathStyle:  true,
	})
	require.NoError(t, err)

	_, err = store.Put(
		context.Background(),
		"requisition/req-0123456789abcdef/att-0123456789abcdef",
		bytes.NewReader([]byte("checksum header check")),
		attachmentout.PutOptions{ContentType: "application/pdf"},
	)
	require.NoError(t, err)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	for header := range fake.lastPutHeader {
		require.NotContains(t, strings.ToLower(header), "x-amz-checksum-")
		require.NotEqual(t, "x-amz-sdk-checksum-algorithm", strings.ToLower(header))
	}
}

func TestSupabaseEndpointDerivation(t *testing.T) {
	tests := []struct {
		name    string
		opts    supabaseadapter.Options
		want    string
		wantErr bool
	}{
		{
			name: "project ref",
			opts: supabaseadapter.Options{ProjectRef: "abcdefghijklmnopqrst"},
			want: "https://abcdefghijklmnopqrst.storage.supabase.co/storage/v1/s3",
		},
		{
			name: "explicit endpoint wins",
			opts: supabaseadapter.Options{
				ProjectRef: "abcdefghijklmnopqrst",
				Endpoint:   "http://127.0.0.1:54321/storage/v1/s3",
			},
			want: "http://127.0.0.1:54321/storage/v1/s3",
		},
		{name: "missing project ref", opts: supabaseadapter.Options{}, wantErr: true},
		{name: "invalid project ref", opts: supabaseadapter.Options{ProjectRef: "bad/ref"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := supabaseadapter.Endpoint(tt.opts)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}

func TestSupabaseNewValidatesOptions(t *testing.T) {
	valid := supabaseadapter.Options{
		ProjectRef:      "abcdefghijklmnopqrst",
		Bucket:          fakeBucket,
		Region:          "eu-west-1",
		AccessKeyID:     "key",
		SecretAccessKey: "secret",
	}

	tests := []struct {
		name   string
		mutate func(*supabaseadapter.Options)
	}{
		{name: "missing bucket", mutate: func(o *supabaseadapter.Options) { o.Bucket = "" }},
		{name: "missing region", mutate: func(o *supabaseadapter.Options) { o.Region = "" }},
		{name: "missing access key", mutate: func(o *supabaseadapter.Options) { o.AccessKeyID = "" }},
		{name: "missing secret", mutate: func(o *supabaseadapter.Options) { o.SecretAccessKey = "" }},
		{name: "missing project ref", mutate: func(o *supabaseadapter.Options) { o.ProjectRef = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := valid
			tt.mutate(&opts)
			_, err := supabaseadapter.New(opts)
			require.Error(t, err)
		})
	}
}
