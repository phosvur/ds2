package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const UPLOAD_DIR = "./files"

func main() {
	os.MkdirAll(UPLOAD_DIR, os.ModePerm)

	http.HandleFunc("/folder/", enableCORS(folderHandler))
	http.HandleFunc("/upload/", enableCORS(uploadHandler))
	http.HandleFunc("/delete/", enableCORS(deleteHandler))
	http.HandleFunc("/list", enableCORS(listHandler))

	fmt.Println("Storage server on :4000")
	http.ListenAndServe(":4000", nil)
}

// CREATE FOLDER
func folderHandler(w http.ResponseWriter, r *http.Request) {
	folderPath := filepath.Join(UPLOAD_DIR, r.URL.Path[len("/folder/"):])
	os.MkdirAll(folderPath, os.ModePerm)
	fmt.Fprintf(w, `{"success": true}`)
}

// UPLOAD FILE
func uploadHandler(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path[len("/upload/"):]
	fullPath := filepath.Join(UPLOAD_DIR, path)

	// Create parent directories if they don't exist
	os.MkdirAll(filepath.Dir(fullPath), os.ModePerm)

	// For archive server - version the file if it already exists
	isArchive := r.Header.Get("X-Archive") == "true"
	if isArchive && fileExists(fullPath) {
		timestamp := time.Now().Format("20060102_150405")
		ext := filepath.Ext(fullPath)
		base := fullPath[:len(fullPath)-len(ext)]
		os.Rename(fullPath, fmt.Sprintf("%s_%s%s", base, timestamp, ext))
	}

	dst, err := os.Create(fullPath)
	if err != nil {
		http.Error(w, "Failed to create file", 500)
		return
	}
	defer dst.Close()
	io.Copy(dst, r.Body)

	fmt.Fprintf(w, `{"success": true}`)
}

// DELETE FILE
func deleteHandler(w http.ResponseWriter, r *http.Request) {
	path := filepath.Join(UPLOAD_DIR, r.URL.Path[len("/delete/"):])
	os.Remove(path)
	fmt.Fprintf(w, `{"success": true}`)
}

// LIST FILES (used for sync)
func listHandler(w http.ResponseWriter, r *http.Request) {
	var files []string
	filepath.Walk(UPLOAD_DIR, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(UPLOAD_DIR, path)
		files = append(files, rel)
		return nil
	})
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(files)
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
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
