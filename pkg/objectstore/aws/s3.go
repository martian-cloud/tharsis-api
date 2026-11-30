// Package aws package
package aws

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/feature/s3/manager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	te "gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/errors"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/logger"
	"gitlab.com/infor-cloud/martian-cloud/tharsis/tharsis-api/pkg/objectstore"
)

const (
	// For security reasons, this is not configurable.
	presignURLExpiration = 1 * time.Minute

	// defaultAWSPartitionID is used when nothing is specified
	// for the AWS partition ID in the endpoint resolver.
	defaultAWSPartitionID = "aws"

	// s3DeleteBatchLimit is the maximum number of keys S3's DeleteObjects accepts in one request.
	s3DeleteBatchLimit = 1000
)

// ObjectStore implementation for AWS S3
type ObjectStore struct {
	logger     logger.Logger
	client     *s3.Client
	uploader   *manager.Uploader
	downloader *manager.Downloader
	bucket     string
}

// New returns an S3 implementation of the ObjectStore interface
func New(ctx context.Context, logger logger.Logger, pluginData map[string]string) (*ObjectStore, error) {
	bucket, ok := pluginData["bucket"]
	if !ok {
		return nil, errors.New("s3 object store plugin is missing the 'bucket' field")
	}

	region, ok := pluginData["region"]
	if !ok {
		return nil, errors.New("s3 object store plugin is missing the 'region' field")
	}

	accessKeyID := pluginData["aws_access_key_id"]
	secretKey := pluginData["aws_secret_access_key"]

	// Make sure secretKey is specified when using accessKeyID.
	if accessKeyID != "" && secretKey == "" {
		return nil, errors.New("s3 object store plugin is missing 'aws_secret_access_key' field but using 'aws_access_key_id'")
	}

	// Use a custom endpoint resolver.
	endpointResolver := aws.EndpointResolverWithOptionsFunc(func(_, region string, _ ...interface{}) (aws.Endpoint, error) {
		partitionID := defaultAWSPartitionID // Default
		if id, ok := pluginData["aws_partition_id"]; ok {
			partitionID = id
		}

		if endpoint, ok := pluginData["endpoint"]; ok {
			return aws.Endpoint{
				PartitionID:       partitionID,
				SigningRegion:     region,
				URL:               endpoint,
				HostnameImmutable: true,
			}, nil
		}

		// Allows fallback to default resolution.
		return aws.Endpoint{}, &aws.EndpointNotFoundError{}
	})

	// Otherwise, use default config.
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithDefaultRegion(region), config.WithEndpointResolverWithOptions(endpointResolver))
	if err != nil {
		return nil, err
	}

	// Use custom credentials.
	if accessKeyID != "" {
		awsCfg.Credentials = credentials.NewStaticCredentialsProvider(accessKeyID, secretKey, "")
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		// Suppress log warnings about checksum validation being skipped for GetObject responses.
		// S3 doesn't always return checksums for all objects, and these warnings add noise without actionable value.
		o.DisableLogOutputChecksumValidationSkipped = true
	})
	uploader := manager.NewUploader(client)
	downloader := manager.NewDownloader(client)

	return &ObjectStore{logger, client, uploader, downloader, bucket}, nil
}

// logRequestFailure logs a failed S3 request at a level that matches how expected the failure is.
// A canceled context is not logged, because it means the caller went away. A deadline exceeded is
// logged as a warning, since it can point to slowness worth a look but isn't a fault. Anything else
// is logged as an error. The caller is responsible for returning err.
func (s *ObjectStore) logRequestFailure(ctx context.Context, err error, format string, args ...interface{}) {
	if te.IsContextCanceledError(err) {
		return
	}

	l := s.logger.WithContextFields(ctx)
	if te.IsDeadlineExceededError(err) {
		l.Warnf(format, args...)
		return
	}

	l.Errorf(format, args...)
}

// UploadObject uploads an object to the object store
func (s *ObjectStore) UploadObject(ctx context.Context, key string, body io.Reader, opts ...objectstore.UploadOption) error {
	if objectstore.BuildUploadOptions(opts...).IfAbsent {
		return s.uploadObjectIfAbsent(ctx, key, body)
	}

	_, err := s.uploader.Upload(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
		Body:   body,
	})
	if err != nil {
		s.logRequestFailure(ctx, err, "Failed to upload file to location %v", err)
		return err
	}

	return nil
}

// uploadObjectIfAbsent writes the object only if the key doesn't exist, using a conditional PutObject
// (If-None-Match: *). It uses a single PutObject rather than the multipart uploader, so the condition applies
// to the whole write; create-if-absent objects are small. S3 answers 412 Precondition Failed when the key
// exists, and 409 ConditionalRequestConflict while a concurrent conditional write to the key is in progress,
// which is returned as a plain error so the caller retries.
func (s *ObjectStore) uploadObjectIfAbsent(ctx context.Context, key string, body io.Reader) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}

	_, err = s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentLength: aws.Int64(int64(len(data))),
		IfNoneMatch:   aws.String("*"),
	})
	if err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusPreconditionFailed {
			return objectstore.ErrObjectExists
		}
		s.logRequestFailure(ctx, err, "Failed to upload file to location %v", err)
		return err
	}

	return nil
}

// DownloadObject downloads an object using a concurrent download
func (s *ObjectStore) DownloadObject(ctx context.Context, key string, w io.WriterAt, options *objectstore.DownloadOptions) error {
	s3Options := s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}

	if options != nil {
		s3Options.Range = options.ContentRange
	}

	_, err := s.downloader.Download(ctx, w, &s3Options)
	if err != nil {
		var nsk *types.NoSuchKey
		if errors.As(err, &nsk) {
			return te.New("Key %s not found in bucket %s", key, s.bucket, te.WithErrorCode(te.ENotFound))
		}

		var ae smithy.APIError
		if errors.As(err, &ae) && ae.ErrorCode() == "InvalidRange" {
			return te.New("Range %s not found in %s", *options.ContentRange, key, te.WithErrorCode(te.ENotFound))
		}

		s.logRequestFailure(ctx, err, "Failed to download file from key %s %v", key, err)
		return err
	}

	return nil
}

// GetObjectStream returns an object stream for the object at the specified key
func (s *ObjectStore) GetObjectStream(ctx context.Context, key string, options *objectstore.DownloadOptions) (*objectstore.GetObjectStreamOutput, error) {
	s3Options := s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}

	if options != nil {
		s3Options.Range = options.ContentRange
	}

	result, err := s.client.GetObject(ctx, &s3Options)
	if err != nil {
		var nsk *types.NoSuchKey
		if errors.As(err, &nsk) {
			return nil, te.New("Key %s not found in bucket %s", key, s.bucket, te.WithErrorCode(te.ENotFound))
		}

		var ae smithy.APIError
		if errors.As(err, &ae) && ae.ErrorCode() == "InvalidRange" {
			return nil, te.New("Range %s not found in %s", *options.ContentRange, key, te.WithErrorCode(te.ENotFound))
		}

		s.logRequestFailure(ctx, err, "Failed to get file from key %s %v", key, err)
		return nil, err
	}

	var contentLength int64
	if result.ContentLength != nil {
		contentLength = *result.ContentLength
	}

	return &objectstore.GetObjectStreamOutput{
		Body:          result.Body,
		ContentLength: contentLength,
	}, nil
}

// DoesObjectExist returns a boolean indicating an object's existence.
// It doesn't download the object itself but simply queries for it's metadata.
func (s *ObjectStore) DoesObjectExist(ctx context.Context, key string) (bool, error) {
	input := &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}

	if _, err := s.client.HeadObject(ctx, input); err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}

	return true, nil
}

// GetPresignedURL returns a presigned URL which can be used to temporarily
// provide access to an object from object storage without requiring
// IAM or AWS credentials.
func (s *ObjectStore) GetPresignedURL(ctx context.Context, key string) (string, error) {
	input := &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}

	presignClient := s3.NewPresignClient(s.client, s3.WithPresignExpires(presignURLExpiration))

	presignedReq, err := presignClient.PresignGetObject(ctx, input)
	if err != nil {
		return "", te.Wrap(err, "failed to create presigned URL", te.WithErrorCode(te.EInternal))
	}

	return presignedReq.URL, nil
}

// VerifyPresignedURL is not supported for AWS S3 object store
func (s *ObjectStore) VerifyPresignedURL(context.Context, string) (string, error) {
	return "", errors.New("verifying presigned URLs is not supported for AWS S3 object store")
}

// DeleteObjects deletes objects in batches of up to the S3 per-request limit. Missing keys are not errors.
func (s *ObjectStore) DeleteObjects(ctx context.Context, keys []string) error {
	for start := 0; start < len(keys); start += s3DeleteBatchLimit {
		end := min(start+s3DeleteBatchLimit, len(keys))

		identifiers := make([]types.ObjectIdentifier, 0, end-start)
		for _, key := range keys[start:end] {
			identifiers = append(identifiers, types.ObjectIdentifier{Key: aws.String(key)})
		}

		output, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(s.bucket),
			Delete: &types.Delete{Objects: identifiers, Quiet: aws.Bool(true)},
		})
		if err != nil {
			s.logRequestFailure(ctx, err, "Failed to delete objects: %v", err)
			return err
		}

		// With Quiet=true, only errors are returned. Missing keys are not errors.
		// These are failures S3 reported for specific keys, not context errors, so they stay at ERROR.
		if len(output.Errors) > 0 {
			for _, e := range output.Errors {
				s.logger.WithContextFields(ctx).Errorf("Failed to delete object at key %s: %s", aws.ToString(e.Key), aws.ToString(e.Message))
			}
			return te.New("failed to delete %d object(s) from object storage", len(output.Errors))
		}
	}
	return nil
}
