package localplay

import (
	"encoding/json"
	"net/http"

	"github.com/Aryan-mor/kino/internal/localmedia"
	"github.com/Aryan-mor/kino/internal/setup"
)

// Panel lets the desktop app choose the folders.
type Panel struct{ Service *Service }

// Mount adds the routes under prefix, behind guard.
func (p *Panel) Mount(mux *http.ServeMux, prefix string, guard func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET "+prefix+"/library-folders", guard(p.handleGet))
	mux.HandleFunc("POST "+prefix+"/library-folders", guard(p.handleChange))
}

type view struct {
	Folders []localmedia.Folder `json:"folders"`
	Scanned int64               `json:"scanned"`
}

// view lists the folders as they are now, with what the last scan found in each.
func (s *Service) view() view {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := view{Folders: []localmedia.Folder{}}
	if !s.scanned.IsZero() {
		out.Scanned = s.scanned.Unix()
	}
	for _, dir := range s.dirs {
		folder := localmedia.Folder{Path: dir}
		for _, f := range s.folders {
			if f.Path == dir {
				folder = f
			}
		}
		out.Folders = append(out.Folders, folder)
	}
	return out
}

func (p *Panel) handleGet(w http.ResponseWriter, _ *http.Request) {
	answer(w, http.StatusOK, p.Service.view())
}

func (p *Panel) handleChange(w http.ResponseWriter, r *http.Request) {
	// As for the folders to upload from: the panel is plain HTTP, and this opens files of this computer.
	if !setup.TrustedClient(r) {
		refuse(w, http.StatusForbidden, "Choose folders from this computer or over Tailscale. The panel is plain HTTP.")
		return
	}
	var body struct {
		Add    string `json:"add"`
		Remove string `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil || (body.Add == "") == (body.Remove == "") {
		refuse(w, http.StatusBadRequest, "send a folder to add or to remove")
		return
	}
	var err error
	if body.Add != "" {
		err = p.Service.AddFolder(body.Add)
	} else {
		err = p.Service.RemoveFolder(body.Remove)
	}
	if err != nil {
		refuse(w, http.StatusBadRequest, err.Error())
		return
	}
	p.handleGet(w, r)
}

func refuse(w http.ResponseWriter, status int, message string) {
	answer(w, status, map[string]string{"error": message})
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
