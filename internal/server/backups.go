package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"golang.org/x/crypto/bcrypt"
)

const backupDir = "/state/backups"

var backupName = regexp.MustCompile(`^(pilot|auto)-[0-9]{8}-[0-9]{6}-[a-f0-9]{12}\.pilot$`)
var restoreID = regexp.MustCompile(`^[a-f0-9]{48}$`)
var backupLock sync.Mutex

func (a api) backupRoutes(r chi.Router) {
	r.Get("/backups", a.admin(listBackups))
	r.Get("/backups/{name}", a.admin(downloadBackup))
	r.Post("/backups/{action}", a.admin(a.changeBackup))
	// Sessions are revoked during a restore. Only the requesting browser knows
	// this random receipt, which provides no access to the actual backup.
	r.Get("/restore-status/{job}", func(w http.ResponseWriter, r *http.Request) {
		job := chi.URLParam(r, "job")
		if !restoreID.MatchString(job) {
			fail(w, 404, "unknown")
			return
		}
		status, err := os.ReadFile("/tmp/restore-" + job)
		if err != nil {
			fail(w, 404, "unknown")
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"status": string(status)})
	})
}

type backupItem struct {
	Name string    `json:"name"`
	Size int64     `json:"size"`
	Time time.Time `json:"time"`
}

func listBackups(w http.ResponseWriter, r *http.Request) {
	files, err := os.ReadDir(backupDir)
	if err != nil {
		fail(w, 503, "unavailable")
		return
	}
	items := []backupItem{}
	for _, f := range files {
		if !backupName.MatchString(f.Name()) {
			continue
		}
		if info, err := f.Info(); err == nil && info.Mode().IsRegular() {
			items = append(items, backupItem{f.Name(), info.Size(), info.ModTime()})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Time.After(items[j].Time) })
	json.NewEncoder(w).Encode(items)
}

func downloadBackup(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if !backupName.MatchString(name) {
		fail(w, 404, "unknown")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	http.ServeFile(w, r, filepath.Join(backupDir, name))
}

func (a api) changeBackup(w http.ResponseWriter, r *http.Request) {
	if !backupLock.TryLock() {
		fail(w, 409, "busy")
		return
	}
	defer backupLock.Unlock()
	if _, err := os.Stat("/tmp/pilot-restoring"); !os.IsNotExist(err) {
		fail(w, 409, "busy")
		return
	}
	action := chi.URLParam(r, "action")
	if action == "upload" {
		uploadBackup(w, r)
		return
	}
	var input struct {
		Name, Passphrase, Password, Confirm string
	}
	if !bodyJSON(w, r, &input) || (action != "create" && !backupName.MatchString(input.Name)) {
		fail(w, 400, "invalid")
		return
	}
	switch action {
	case "create", "restore", "delete":
		var hash string
		if len(input.Password) > 72 || a.db.QueryRowContext(r.Context(), "SELECT password_hash FROM users WHERE username='admin'").Scan(&hash) != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(input.Password)) != nil {
			fail(w, 403, "password")
			return
		}
		if action == "delete" {
			if input.Confirm != input.Name || os.Remove(filepath.Join(backupDir, input.Name)) != nil {
				fail(w, 400, "failed")
				return
			}
			io.WriteString(w, "{}")
			return
		}
		if action == "restore" && input.Confirm != "RIPRISTINA" {
			fail(w, 400, "confirm")
			return
		}
	case "verify":
	default:
		fail(w, 404, "unknown")
		return
	}
	if utf8.RuneCountInString(input.Passphrase) < 12 || len(input.Passphrase) > 1024 {
		fail(w, 400, "invalid")
		return
	}
	conn, err := net.DialTimeout("unix", "/tmp/pilot-backup.sock", 3*time.Second)
	if err != nil {
		fail(w, 503, "unavailable")
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Minute))
	err = json.NewEncoder(conn).Encode(map[string]string{"action": action, "name": input.Name, "passphrase": input.Passphrase})
	var result map[string]any
	if err != nil || json.NewDecoder(conn).Decode(&result) != nil {
		fail(w, 503, "failed")
		return
	}
	if code, ok := result["error"].(string); ok {
		fail(w, 400, code)
		return
	}
	json.NewEncoder(w).Encode(result)
}

// Only re-import bytes previously exported on this instance. Never accept
// file paths or PostgreSQL instructions supplied by an upload.
func uploadBackup(w http.ResponseWriter, r *http.Request) {
	const limit = 60 << 30
	if r.ContentLength <= 0 || r.ContentLength > limit+64 {
		fail(w, 413, "size")
		return
	}
	http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Minute))
	tmp, err := os.CreateTemp(backupDir, ".upload-*")
	if err != nil {
		fail(w, 500, "failed")
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	digest := sha256.New()
	if n, err := io.Copy(io.MultiWriter(tmp, digest), http.MaxBytesReader(w, r.Body, limit+64)); err != nil || n != r.ContentLength || tmp.Sync() != nil {
		fail(w, 400, "failed")
		return
	}
	marker := fmt.Sprintf(".trusted-%x", digest.Sum(nil))
	data, err := os.ReadFile(filepath.Join(backupDir, marker))
	name := strings.TrimSpace(string(data))
	if err != nil || !backupName.MatchString(name) {
		fail(w, 400, "untrusted")
		return
	}
	if err = os.Link(tmp.Name(), filepath.Join(backupDir, name)); err != nil && !os.IsExist(err) {
		fail(w, 500, "failed")
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"name": name})
}
