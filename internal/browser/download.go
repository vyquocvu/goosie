package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/net"
)

var ErrDownloadCanceled = errors.New("goosie: download canceled")

type ResumeDownloadPlan struct {
	Mgr        *download.Manager
	Client     net.HTTP
	ItemID     string
	URL        string
	TempPath   string
	Received   int64
	TargetPath string
	Dir        string
	Name       string
}

func (p *ResumeDownloadPlan) Register() {
	if p == nil || p.Mgr == nil {
		return
	}
	p.Mgr.SetTemp(p.ItemID, p.TempPath, p.Received)
	p.Mgr.SetResume(p.ItemID, p.Run)
}

func (p *ResumeDownloadPlan) Run() {
	item := p.Mgr.Get(p.ItemID)
	if item == nil || (item.Status != download.StatusPaused && item.Status != download.StatusActive) {
		return
	}
	if item.TempPath != "" {
		p.TempPath = item.TempPath
	}
	if item.DownloadedBytes > 0 {
		p.Received = item.DownloadedBytes
	}
	ranged, ok := p.Client.(net.RangeStreamingHTTP)
	if !ok {
		p.Mgr.Fail(p.ItemID, errors.New("goosie: download client cannot continue a partial transfer"))
		return
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	res, err := ranged.GetStreamRange(ctx, p.URL, p.Received)
	if err != nil {
		p.Mgr.Fail(p.ItemID, err)
		return
	}
	defer res.Close()

	switch res.StatusCode {
	case http.StatusPartialContent:
	case http.StatusRequestedRangeNotSatisfiable:
		sum, hashErr := download.HashFile(p.TempPath)
		if hashErr != nil {
			p.Mgr.Fail(p.ItemID, hashErr)
			return
		}
		p.finish(p.Received, sum)
		return
	case http.StatusOK:
		p.restart(ctx, cancel, res)
		return
	default:
		p.Mgr.Fail(p.ItemID, fmt.Errorf("goosie: resume %s: server returned %d instead of 206", net.RedactURL(p.URL), res.StatusCode))
		return
	}

	p.Mgr.SetCancel(p.ItemID, func() {
		cancel(ErrDownloadCanceled)
		res.Cancel()
	})
	p.Mgr.SetPause(p.ItemID, func() {
		cancel(download.ErrPaused)
		res.Cancel()
	})

	total, sum, err := download.AppendToTemp(ctx, p.TempPath, res.Body, p.progressReporter())
	if errors.Is(err, download.ErrPaused) {
		p.Received = total
		p.Register()
		return
	}
	if err != nil {
		p.Mgr.Fail(p.ItemID, err)
		return
	}
	p.finish(total, sum)
}

func (p *ResumeDownloadPlan) restart(ctx context.Context, cancel context.CancelCauseFunc, res *net.StreamResponse) {
	_ = os.Remove(p.TempPath)
	p.TempPath = ""
	p.Received = 0
	p.Mgr.Restart(p.ItemID, res.ContentLength)

	p.Mgr.SetCancel(p.ItemID, func() {
		cancel(ErrDownloadCanceled)
		res.Cancel()
	})
	p.Mgr.SetPause(p.ItemID, func() {
		cancel(download.ErrPaused)
		res.Cancel()
	})

	var result download.StreamResult
	var err error
	if p.TargetPath != "" {
		result, err = download.SaveStreamToPausable(ctx, p.TargetPath, res.Body, p.progressReporter())
	} else {
		result, err = download.SaveStreamPausable(ctx, p.Dir, p.Name, res.Body, p.progressReporter())
	}
	if errors.Is(err, download.ErrPaused) {
		p.TempPath = result.TempPath
		p.Received = result.Bytes
		p.Register()
		return
	}
	if err != nil {
		p.Mgr.Fail(p.ItemID, err)
		return
	}
	p.Mgr.UpdateProgress(p.ItemID, result.Bytes)
	p.Mgr.CompleteWithDigest(p.ItemID, result.Path, result.Digest.String())
	if it := p.Mgr.Get(p.ItemID); it == nil || it.Status != download.StatusCompleted {
		_ = os.Remove(result.Path)
	}
}

func (p *ResumeDownloadPlan) progressReporter() func(int64) {
	lastBytes := p.Received
	lastAt := time.Now()
	return func(downloaded int64) {
		if downloaded-lastBytes >= 512*1024 || time.Since(lastAt) >= 250*time.Millisecond {
			p.Mgr.UpdateProgress(p.ItemID, downloaded)
			lastBytes = downloaded
			lastAt = time.Now()
		}
	}
}

func (p *ResumeDownloadPlan) finish(total int64, sum download.Digest) {
	var finalPath string
	var err error
	if p.TargetPath != "" {
		err = download.FinalizeTempTo(p.TempPath, p.TargetPath)
		finalPath = p.TargetPath
	} else {
		finalPath, err = download.FinalizeTemp(p.TempPath, p.Dir, p.Name)
	}
	if err != nil {
		p.Mgr.Fail(p.ItemID, err)
		return
	}
	p.Mgr.UpdateProgress(p.ItemID, total)
	p.Mgr.CompleteWithDigest(p.ItemID, finalPath, sum.String())
	if it := p.Mgr.Get(p.ItemID); it == nil || it.Status != download.StatusCompleted {
		_ = os.Remove(finalPath)
	}
}

func RunDownloadPageAction(mgr *download.Manager, u *url.URL) string {
	if u == nil {
		return ""
	}
	action := u.Query().Get("action")
	switch action {
	case "open", "reveal":
		path := u.Query().Get("path")
		if id := u.Query().Get("id"); id != "" {
			if mgr == nil {
				return NoticeHTML("err", "Download action rejected: download storage is unavailable.")
			}
			item := mgr.Get(id)
			if item == nil || item.Status != download.StatusCompleted || item.LocalPath == "" {
				return NoticeHTML("err", "Download action rejected: the completed download was not found.")
			}
			path = item.LocalPath
		}
		if mgr == nil {
			return NoticeHTML("err", "Download action rejected: download storage is unavailable.")
		}
		if path == "" {
			return NoticeHTML("err", "Download action rejected: no file path was provided.")
		}
		var err error
		message := "Downloaded file opened."
		if action == "open" {
			err = mgr.OpenFile(path)
		} else {
			err = mgr.ShowInFolder(path)
			message = "Downloaded file revealed."
		}
		if err != nil {
			return NoticeHTML("err", "Download action rejected: "+err.Error()+".")
		}
		return NoticeHTML("ok", message)
	case "clear":
		if mgr != nil {
			mgr.ClearCompleted()
		}
	case "cancel":
		id := u.Query().Get("id")
		if mgr != nil && id != "" {
			mgr.Cancel(id)
		}
	case "pause":
		id := u.Query().Get("id")
		if mgr != nil && id != "" {
			mgr.Pause(id)
		}
	case "resume":
		id := u.Query().Get("id")
		if mgr != nil && id != "" {
			mgr.Resume(id)
		}
	}
	return ""
}

func DownloadPageDir(managerDir, configuredDir string) string {
	dir := configuredDir
	if managerDir != "" {
		dir = managerDir
	}
	if dir == "" {
		dir = "~/Downloads"
	}
	return dir
}
