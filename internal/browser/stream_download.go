package browser

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/net"
)

var ErrDownloadSaveCanceled = errors.New("goosie: download save dialog canceled")

type SavePathPicker interface {
	ChooseSavePath(directory, filename string) (path string, chosen bool, err error)
}

type StreamDownloadDeps struct {
	Mgr            *download.Manager
	Client         net.HTTP
	URL            string
	Name           string
	ContentLength  int64
	Body           io.Reader
	CancelStream   func()
	SavePathPicker SavePathPicker
	DownloadDir    string
}

type StreamDownloadOutcome struct {
	SavedPath    string
	Paused       bool
	PausedItemID string
	Err          error
}

func ExecuteStreamDownload(ctx context.Context, deps StreamDownloadDeps) StreamDownloadOutcome {
	name := deps.Name
	targetPath := ""
	if deps.SavePathPicker != nil {
		chosenPath, chosen, pickErr := deps.SavePathPicker.ChooseSavePath(deps.DownloadDir, name)
		if pickErr != nil {
			return StreamDownloadOutcome{Err: pickErr}
		}
		if ctx.Err() != nil {
			return StreamDownloadOutcome{Err: ctx.Err()}
		}
		if !chosen {
			return StreamDownloadOutcome{Err: ErrDownloadSaveCanceled}
		}
		if strings.TrimSpace(chosenPath) == "" {
			return StreamDownloadOutcome{Err: errors.New("goosie: save dialog returned an empty path")}
		}
		targetPath = chosenPath
		name = filepath.Base(targetPath)
	}
	downloadCtx, cancel := context.WithCancelCause(ctx)
	var itemID string
	if deps.Mgr != nil {
		it := deps.Mgr.CreateItem(deps.URL, name, deps.ContentLength)
		itemID = it.ID
		deps.Mgr.SetCancel(itemID, func() {
			cancel(ErrDownloadCanceled)
			if deps.CancelStream != nil {
				deps.CancelStream()
			}
		})
		deps.Mgr.SetPause(itemID, func() {
			cancel(download.ErrPaused)
			if deps.CancelStream != nil {
				deps.CancelStream()
			}
		})
	}
	lastProgressBytes := int64(0)
	lastProgressAt := time.Now()
	progress := func(downloaded int64) {
		if deps.Mgr != nil && itemID != "" && (lastProgressBytes == 0 || downloaded-lastProgressBytes >= 512*1024 || time.Since(lastProgressAt) >= 250*time.Millisecond) {
			deps.Mgr.UpdateProgress(itemID, downloaded)
			lastProgressBytes = downloaded
			lastProgressAt = time.Now()
		}
	}
	var result download.StreamResult
	var saveErr error
	if targetPath != "" {
		result, saveErr = download.SaveStreamToPausable(downloadCtx, targetPath, deps.Body, progress)
	} else {
		result, saveErr = download.SaveStreamPausable(downloadCtx, deps.DownloadDir, name, deps.Body, progress)
	}
	cancel(nil)
	if errors.Is(saveErr, download.ErrPaused) {
		if deps.Mgr != nil && itemID != "" {
			plan := &ResumeDownloadPlan{
				Mgr:        deps.Mgr,
				Client:     deps.Client,
				ItemID:     itemID,
				URL:        deps.URL,
				TempPath:   result.TempPath,
				Received:   result.Bytes,
				TargetPath: targetPath,
				Dir:        deps.DownloadDir,
				Name:       name,
			}
			plan.Register()
		}
		return StreamDownloadOutcome{Paused: true, PausedItemID: itemID}
	}
	savedPath := result.Path
	downloaded := result.Bytes
	digest := result.Digest
	if saveErr != nil {
		if deps.Mgr != nil && itemID != "" {
			if errors.Is(saveErr, context.Canceled) {
				deps.Mgr.Cancel(itemID)
			} else if it := deps.Mgr.Get(itemID); it != nil && it.Status != download.StatusCanceled {
				deps.Mgr.Fail(itemID, saveErr)
			}
		}
		return StreamDownloadOutcome{Err: saveErr}
	}
	if deps.Mgr != nil && itemID != "" {
		deps.Mgr.UpdateProgress(itemID, downloaded)
		deps.Mgr.CompleteWithDigest(itemID, savedPath, digest.String())
		if it := deps.Mgr.Get(itemID); it == nil || it.Status != download.StatusCompleted {
			_ = os.Remove(savedPath)
			return StreamDownloadOutcome{Err: context.Canceled}
		}
	}
	return StreamDownloadOutcome{SavedPath: savedPath}
}
