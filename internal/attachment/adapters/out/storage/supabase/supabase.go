// Package supabase implements the attachment FileStorage and SignedURLProvider
// ports with Supabase Storage. Supabase exposes an S3-compatible endpoint, so
// this adapter only derives the endpoint from the project ref and delegates all
// object operations to the S3 adapter.
package supabase

import (
	"fmt"
	"regexp"
	"strings"

	s3adapter "github.com/AppeiYA/requisition-system/internal/attachment/adapters/out/storage/s3"
)

// Options is the Supabase-specific configuration the composition root passes
// to the adapter. Endpoint overrides the project-ref-derived URL and is useful
// for self-hosted or local Supabase.
type Options struct {
	ProjectRef      string
	Endpoint        string
	Bucket          string
	Region          string
	AccessKeyID     string
	SecretAccessKey string
	ForcePathStyle  bool
	UseSSL          bool
}

// projectRefPattern keeps a project ref from injecting a path or host into the
// derived endpoint. Supabase refs are lowercase letters, digits and hyphens.
var projectRefPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Endpoint returns the S3 endpoint to use. An explicit endpoint wins; otherwise
// the URL is derived from the project ref using Supabase's direct storage
// hostname, which avoids an extra redirect for object traffic.
func Endpoint(opts Options) (string, error) {
	if endpoint := strings.TrimSpace(opts.Endpoint); endpoint != "" {
		return endpoint, nil
	}

	projectRef := strings.TrimSpace(opts.ProjectRef)
	if projectRef == "" {
		return "", fmt.Errorf("Supabase project ref or S3 endpoint is required")
	}
	if !projectRefPattern.MatchString(projectRef) {
		return "", fmt.Errorf("invalid Supabase project ref %q", projectRef)
	}
	return "https://" + projectRef + ".storage.supabase.co/storage/v1/s3", nil
}

// New builds a Supabase-backed store. Static S3 credentials are required:
// Supabase's S3 protocol does not use an instance or task role.
func New(opts Options) (*s3adapter.Storage, error) {
	bucket := strings.TrimSpace(opts.Bucket)
	if bucket == "" {
		return nil, fmt.Errorf("Supabase storage bucket is required")
	}
	region := strings.TrimSpace(opts.Region)
	if region == "" {
		return nil, fmt.Errorf("Supabase S3 region is required")
	}
	if strings.TrimSpace(opts.AccessKeyID) == "" || strings.TrimSpace(opts.SecretAccessKey) == "" {
		return nil, fmt.Errorf("Supabase S3 access key ID and secret access key are required")
	}

	endpoint, err := Endpoint(opts)
	if err != nil {
		return nil, err
	}

	return s3adapter.New(s3adapter.Options{
		Bucket:                  bucket,
		Region:                  region,
		Endpoint:                endpoint,
		AccessKeyID:             opts.AccessKeyID,
		SecretAccessKey:         opts.SecretAccessKey,
		ForcePathStyle:          opts.ForcePathStyle,
		UseSSL:                  opts.UseSSL,
		DisableRequestChecksums: true,
	})
}
