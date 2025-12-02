// storage.go
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Task struct {
	ID        int    `json:"id"`
	Text      string `json:"text"`
	Done      bool   `json:"done"`
	CreatedAt string `json:"created_at"`
}

type ChatTasks struct {
	Tasks  []Task `json:"tasks"`
	NextID int    `json:"next_id"`
}

type Storage struct {
	Chats    map[int64]ChatTasks `json:"chats"`
	FileName string              `json:"-"`
	mu       sync.RWMutex
}

func NewStorage(filename string) (*Storage, error) {
	// Гарантируем существование каталога
	if dir := filepath.Dir(filename); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("mkdir %s: %w", dir, err)
		}
	}

	s := &Storage{
		Chats:    make(map[int64]ChatTasks),
		FileName: filename,
	}

	data, err := os.ReadFile(filename)
	if err != nil {
		if os.IsNotExist(err) {
			// файл создадим при первом save()
			return s, nil
		}
		return nil, err
	}

	// Почистим битые UTF-8 байты
	if !utf8.Valid(data) {
		log.Printf("⚠️ Невалидные байты в %s, заменяем на U+FFFD", filename)
		data = bytes.ToValidUTF8(data, []byte("\ufffd"))
	}

	if len(bytes.TrimSpace(data)) == 0 {
		// пустой файл — игнорируем
		return s, nil
	}

	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("unmarshal storage: %w", err)
	}

	return s, nil
}

// GetTasksText возвращает отформатированный список и флаг "есть ли задачи".
func (s *Storage) GetTasksText(chatID int64) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock() // ← ВАЖНО: скобки ()

	chat, exists := s.Chats[chatID]
	if !exists || len(chat.Tasks) == 0 {
		return "📭 Нет активных задач.", false
	}

	var lines []string
	for _, t := range chat.Tasks {
		status := "📌"
		if t.Done {
			status = "✅"
		}
		lines = append(lines, fmt.Sprintf("%s [%d] %s (создана: %s)", status, t.ID, t.Text, t.CreatedAt))
	}

	result := "📋 Список задач:\n\n" + strings.Join(lines, "\n")
	return result, true
}

// Для обратной совместимости, если где-то ещё используется старое API.
func (s *Storage) GetTasks(chatID int64) string {
	text, _ := s.GetTasksText(chatID)
	return text
}

func (s *Storage) AddTask(chatID int64, text string) int {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Очистка строки от битых UTF-8
	if !utf8.ValidString(text) {
		log.Printf("⚠️ Невалидный UTF-8 в тексте задачи, чистим")
		text = string(bytes.ToValidUTF8([]byte(text), []byte(" ")))
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return -1 // признак ошибки
	}

	chat := s.Chats[chatID]
	if chat.Tasks == nil {
		chat = ChatTasks{Tasks: []Task{}, NextID: 1}
	}

	task := Task{
		ID:        chat.NextID,
		Text:      text,
		Done:      false,
		CreatedAt: time.Now().Format("2006-01-02 15:04"),
	}

	chat.Tasks = append(chat.Tasks, task)
	id := chat.NextID
	chat.NextID++
	s.Chats[chatID] = chat

	if err := s.saveLocked(); err != nil {
		log.Printf("save after AddTask: %v", err)
	}
	return id
}

func (s *Storage) MarkDone(chatID int64, id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	chat, exists := s.Chats[chatID]
	if !exists {
		return false
	}

	for i := range chat.Tasks {
		if chat.Tasks[i].ID == id && !chat.Tasks[i].Done {
			chat.Tasks[i].Done = true
			s.Chats[chatID] = chat
			if err := s.saveLocked(); err != nil {
				log.Printf("save after MarkDone: %v", err)
			}
			return true
		}
	}
	return false
}

func (s *Storage) DeleteTask(chatID int64, id int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	chat, exists := s.Chats[chatID]
	if !exists {
		return false
	}

	for i, t := range chat.Tasks {
		if t.ID == id {
			chat.Tasks = append(chat.Tasks[:i], chat.Tasks[i+1:]...)
			s.Chats[chatID] = chat
			if err := s.saveLocked(); err != nil {
				log.Printf("save after DeleteTask: %v", err)
			}
			return true
		}
	}
	return false
}

// saveLocked выполняет атомарную запись файла.
// Предполагается, что вызывается ПОД s.mu.Lock().
func (s *Storage) saveLocked() error {
	// marshal под уже удерживаемым Lock — консистентный снимок
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(s.FileName)
	base := filepath.Base(s.FileName)

	tmp, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil {
		_ = os.Remove(tmpName)
		return werr
	}
	if cerr != nil {
		_ = os.Remove(tmpName)
		return cerr
	}

	// Атомарно заменяем
	if err := os.Rename(tmpName, s.FileName); err != nil {
		_ = os.Remove(tmpName)
		return err
	}

	// Правильные права (на случай первого создания)
	_ = os.Chmod(s.FileName, 0o644)
	return nil
}
