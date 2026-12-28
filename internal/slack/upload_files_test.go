package slackclient

import (
	"context"
	"fmt"
	"io"

	"github.com/slack-go/slack"
)

// uploadRecorder is a mockSlackAPI that records the V2 upload steps.
type uploadRecorder struct {
	mockSlackAPI
	gets        []slack.GetUploadURLExternalParameters
	uploads     []slack.UploadToURLParameters
	bodies      []string
	completes   []slack.CompleteUploadExternalParameters
	getErr      error
	getErrOn    int // 1-based; 0 means every get fails when getErr is set
	uploadErr   error
	uploadOn    int
	completeErr error
}

func (r *uploadRecorder) install() {
	n := 0
	r.getUploadURLExternalContextFn = func(ctx context.Context, params slack.GetUploadURLExternalParameters) (*slack.GetUploadURLExternalResponse, error) {
		r.gets = append(r.gets, params)
		n++
		if r.getErr != nil && (r.getErrOn == 0 || r.getErrOn == n) {
			return nil, r.getErr
		}
		return &slack.GetUploadURLExternalResponse{
			UploadURL: fmt.Sprintf("https://files.slack.com/upload/%d", n),
			FileID:    fmt.Sprintf("F%d", n),
		}, nil
	}
	r.uploadToURLFn = func(ctx context.Context, params slack.UploadToURLParameters) error {
		body, err := io.ReadAll(params.Reader)
		if err != nil {
			return err
		}
		r.bodies = append(r.bodies, string(body))
		params.Reader = nil
		r.uploads = append(r.uploads, params)
		if r.uploadErr != nil && (r.uploadOn == 0 || r.uploadOn == len(r.uploads)) {
			return r.uploadErr
		}
		return nil
	}
	r.completeUploadExternalContextFn = func(ctx context.Context, params slack.CompleteUploadExternalParameters) (*slack.CompleteUploadExternalResponse, error) {
		r.completes = append(r.completes, params)
		if r.completeErr != nil {
			return nil, r.completeErr
		}
		return &slack.CompleteUploadExternalResponse{Files: params.Files}, nil
	}
}
