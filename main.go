package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/joho/godotenv"
	_ "github.com/mattn/go-sqlite3"
)

var mySigningKey = []byte("AllYourBase")

func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("no .env file found")
	}

	db, err := sql.Open("sqlite3", "./urlshorten.db")
	if err != nil {
		log.Fatal(err)
	}
	defer func() {
		db.Close()
	}()

	if err := db.Ping(); err != nil {
		log.Fatal(err)
	}

	// Initialize database table
	if err := initDB(db); err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/login", loginHandler)

	storage := NewSQLiteStorage(db)
	handler := newShortenHandler(storage)
	mux.HandleFunc("/shorten", handler.ServeHTTP)

	redirectHandler := &redirectHandler{db: db}
	mux.HandleFunc("/{shorturl}", redirectHandler.ServeHTTP)

	srv := &http.Server{
		Handler: mux,
		Addr:    ":" + os.Getenv("PORT"),
	}

	log.Printf("api serving on %s...\n", os.Getenv("PORT"))
	srv.ListenAndServe()
}

func initDB(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS urls (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			key TEXT UNIQUE NOT NULL,
			original_url TEXT NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		)
	`)
	return err
}

func NewSQLiteStorage(db *sql.DB) *SQLStorage {
	return &SQLStorage{db: db}
}

type SQLStorage struct {
	db *sql.DB
}

func (s *SQLStorage) Save(shortenURL, originalURL string) error {
	_, err := s.db.Exec("INSERT INTO urls (key, original_url) VALUES (?, ?)", shortenURL, originalURL)
	return err
}

type URLBody struct {
	URL string `json:"url" binding:"required"`
}

const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

type shortenHandler struct {
	// db      *sql.DB
	storage ShortenURLSaver
}

type ShortenURLSaver interface {
	Save(shortenURL, originalURL string) error
}

func newShortenHandler(storage ShortenURLSaver) *shortenHandler {
	return &shortenHandler{storage: storage}
}

func (handler *shortenHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var payload URLBody

	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	const size = 6
	var shartenKey [size]byte
	for i := range size {
		shartenKey[i] = charset[rand.Intn(len(charset))]
	}

	if err := handler.storage.Save(string(shartenKey[:]), payload.URL); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"short_url": fmt.Sprintf("http://localhost:8080/%s", string(shartenKey[:])),
	})
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(5 * time.Minute)),
		Issuer:    "test",
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	ss, err := token.SignedString(mySigningKey)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(map[string]string{
		"token": ss,
	})
}

func authenMiddleware(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authen := r.Header.Get("Authentication")
		tokenString := authen[7:]

		_, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
			// hmacSampleSecret is a []byte containing your secret, e.g. []byte("my_secret_key")
			return mySigningKey, nil
		}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		handler(w, r)
	}
}

type redirectHandler struct {
	db *sql.DB
}

func (handler *redirectHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("shorturl")

	var originalURL string

	if err := handler.db.QueryRow("SELECT original_url FROM urls WHERE key= ?", key).Scan(&originalURL); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	http.Redirect(w, r, originalURL, http.StatusFound)
}
