package browser

import (
	"bytes"
	"fmt"
	"io"

	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/net"
)

func ReadStreamPrefix(body io.Reader) ([]byte, io.Reader, error) {
	prefix := make([]byte, 5)
	n, readErr := io.ReadFull(body, prefix)
	if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
		return nil, nil, fmt.Errorf("goosie: read response: %w", readErr)
	}
	prefix = prefix[:n]
	return prefix, io.MultiReader(bytes.NewReader(prefix), body), nil
}

func ReadInlineStreamBody(body io.Reader, contentLength int64) ([]byte, error) {
	if StreamContentTooLarge(contentLength) {
		return nil, net.ErrResponseTooLarge
	}
	data, readErr := io.ReadAll(io.LimitReader(body, net.MaxResponseBytes+1))
	if BodyTooLarge(len(data)) {
		return nil, net.ErrResponseTooLarge
	}
	if readErr != nil {
		return nil, fmt.Errorf("goosie: read response: %w", readErr)
	}
	return data, nil
}

type StreamClassifyDeps struct {
	HasStream          bool
	Body               io.Reader
	ContentLength      int64
	IsAttachment       bool
	ContentType        string
	ContentDisposition string
	URL                string
	IsPDFPrefix        func(prefix []byte) bool
}

type StreamClassifyResult struct {
	StreamBody     io.Reader
	StreamIsPDF    bool
	IsAttachment   bool
	InlineBody     []byte
	ConsumedStream bool
}

func ExecuteStreamClassification(deps StreamClassifyDeps) (StreamClassifyResult, error) {
	res := StreamClassifyResult{IsAttachment: deps.IsAttachment}
	if !deps.HasStream {
		return res, nil
	}
	prefix, joined, err := ReadStreamPrefix(deps.Body)
	if err != nil {
		return StreamClassifyResult{}, err
	}
	streamIsPDF := !deps.IsAttachment && deps.IsPDFPrefix(prefix)
	isAttachment := deps.IsAttachment
	if PromoteStreamAttachment(download.ShouldDownload(deps.ContentType, deps.ContentDisposition), isAttachment, streamIsPDF) {
		isAttachment = true
	}
	res.StreamBody = joined
	res.StreamIsPDF = streamIsPDF
	res.IsAttachment = isAttachment
	if !isAttachment || streamIsPDF {
		body, err := ReadInlineStreamBody(joined, deps.ContentLength)
		if err != nil {
			return StreamClassifyResult{}, err
		}
		res.InlineBody = body
		res.ConsumedStream = true
	}
	return res, nil
}

func ExecuteBufferedDownload(mgr *download.Manager, url, name, dir string, body []byte) (string, error) {
	var itemID string
	if mgr != nil {
		it := mgr.CreateItem(url, name, int64(len(body)))
		itemID = it.ID
	}
	savedPath, saveErr := download.Save(dir, name, body)
	if saveErr != nil {
		if mgr != nil && itemID != "" {
			mgr.Fail(itemID, saveErr)
		}
		return "", saveErr
	}
	if mgr != nil && itemID != "" {
		mgr.CompleteWithDigest(itemID, savedPath, download.Sum(body).String())
	}
	return savedPath, nil
}
