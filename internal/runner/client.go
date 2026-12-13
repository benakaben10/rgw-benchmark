package runner

import (
	"crypto/tls"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"rgwbench/internal/scenario"
)

// NewClient tao S3 client cho mot target: khong retry (moi loi duoc dem), checksum theo cau hinh.
func NewClient(t scenario.Target, conc int, timeout time.Duration) *s3.Client {
	tr := &http.Transport{
		MaxIdleConns: conc * 2, MaxIdleConnsPerHost: conc * 2, IdleConnTimeout: 90 * time.Second,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: t.InsecureTLS}, //nolint:gosec // chi khi nguoi dung bat
	}
	req, resp := aws.RequestChecksumCalculationWhenRequired, aws.ResponseChecksumValidationWhenRequired
	if t.Checksum == "when_supported" {
		req, resp = aws.RequestChecksumCalculationWhenSupported, aws.ResponseChecksumValidationWhenSupported
	}
	return s3.New(s3.Options{
		Region: t.Region, BaseEndpoint: aws.String(t.Endpoint), UsePathStyle: *t.PathStyle,
		Credentials:                credentials.NewStaticCredentialsProvider(t.AccessKey, t.SecretKey, ""),
		HTTPClient:                 &http.Client{Transport: tr, Timeout: timeout},
		RequestChecksumCalculation: req, ResponseChecksumValidation: resp,
		RetryMaxAttempts: 1,
	})
}
