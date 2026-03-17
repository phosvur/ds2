package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"

	_ "github.com/lib/pq"
)

var db *sql.DB

var storageServers = map[string]string{
	"main":    "http://139.59.110.4:4000",
	"standby": "http://178.128.211.100:4000",
	"archive": "http://139.59.110.167:4000",
}

func main() {
	var err error
	db, err = sql.Open("postgres", os.Getenv("DATABASE_URL"))
	if err != nil {
		panic(err)
	}
	db.Exec(`CREATE TABLE IF NOT EXISTS files (
		id SERIAL PRIMARY KEY,
		path TEXT NOT NULL,
		is_folder BOOLEAN DEFAULT false,
		created_at TIMESTAMP DEFAULT NOW()
	)`)

	http.HandleFunc("/folder/", enableCORS(handleFolder))
	http.HandleFunc("/upload/", enableCORS(handleUpload))
	http.HandleFunc("/delete/", enableCORS(handleDelete))
	http.HandleFunc("/sync", enableCORS(handleSync))

	fmt.Println("Central service on :5000")
	http.ListenAndServe(":5000", nil)
}

// CREATE FOLDER on all 3 servers
func handleFolder(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path[len("/folder/"):]

	for _, url := range storageServers {
		req, _ := http.NewRequest(http.MethodPost, url+"/folder/"+path, nil)
		http.DefaultClient.Do(req)
	}

	db.Exec(`INSERT INTO files (path, is_folder) VALUES ($1, true) ON CONFLICT DO NOTHING`, path)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "folder": path})
}

// UPLOAD FILE - replicate to all 3 servers
func handleUpload(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path[len("/upload/"):]
	data, _ := io.ReadAll(r.Body)

	for name, url := range storageServers {
		req, _ := http.NewRequest(http.MethodPost, url+"/upload/"+path, bytes.NewReader(data))
		if name == "archive" {
			req.Header.Set("X-Archive", "true")
		}
		http.DefaultClient.Do(req)
	}

	db.Exec(`INSERT INTO files (path) VALUES ($1) ON CONFLICT DO NOTHING`, path)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "file": path})
}

// DELETE FILE - remove from main and standby only, NOT archive
func handleDelete(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path[len("/delete/"):]

	for name, url := range storageServers {
		if name == "archive" {
			continue // skip archive server
		}
		req, _ := http.NewRequest(http.MethodDelete, url+"/delete/"+path, nil)
		http.DefaultClient.Do(req)
	}

	db.Exec(`DELETE FROM files WHERE path = $1`, path)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "deleted": path})
}

// SYNC - copy all files from main to standby
func handleSync(w http.ResponseWriter, r *http.Request) {
	// Get file list from main server
	resp, err := http.Get(storageServers["main"] + "/list")
	if err != nil {
		http.Error(w, "Failed to reach main server", 500)
		return
	}
	defer resp.Body.Close()

	var files []string
	json.NewDecoder(resp.Body).Decode(&files)

	// Copy each file from main to standby
	for _, file := range files {
		resp, err := http.Get(storageServers["main"] + "/upload/" + file)
		if err != nil {
			continue
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		req, _ := http.NewRequest(http.MethodPost,
			storageServers["standby"]+"/upload/"+file,
			bytes.NewReader(data))
		http.DefaultClient.Do(req)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true, "synced": len(files)})
}

func enableCORS(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next(w, r)
	}
}
