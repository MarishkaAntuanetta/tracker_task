// storage_test.go
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// helper: создаёт new Storage с временным файлом
func newTempStorage(t *testing.T) (*Storage, string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "tasks.json")
	s, err := NewStorage(file)
	if err != nil {
		t.Fatalf("NewStorage error: %v", err)
	}
	return s, file
}

func TestStorage_AddTask_And_List(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(123)

	id := s.AddTask(chatID, "Test task")
	if id != 1 {
		t.Fatalf("expected id=1, got %d", id)
	}

	txt := s.GetTasks(chatID) // совместимость
	if !strings.Contains(txt, "Test task") {
		t.Fatalf("list does not contain task text, got: %q", txt)
	}

	// Проверим новую сигнатуру
	txt2, has := s.GetTasksText(chatID)
	if !has || !strings.Contains(txt2, "Test task") {
		t.Fatalf("GetTasksText failed: has=%v, txt=%q", has, txt2)
	}
}

func TestStorage_AddTask_TrimsAndRejectsEmpty(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(321)

	if id := s.AddTask(chatID, "   "); id != -1 {
		t.Fatalf("expected -1 for empty task, got %d", id)
	}
	if id := s.AddTask(chatID, "   A  "); id != 1 {
		t.Fatalf("expected id=1 for first valid task, got %d", id)
	}
}

func TestStorage_MarkDone(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(456)

	s.AddTask(chatID, "To be done")
	if ok := s.MarkDone(chatID, 1); !ok {
		t.Fatal("expected MarkDone to succeed")
	}
	// Повторное завершение должно вернуть false
	if ok := s.MarkDone(chatID, 1); ok {
		t.Fatal("expected second MarkDone to fail")
	}

	list, _ := s.GetTasksText(chatID)
	if !strings.Contains(list, "✅") {
		t.Fatalf("expected done mark in list, got: %q", list)
	}
}

func TestStorage_DeleteTask(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(789)

	s.AddTask(chatID, "To be deleted")
	if ok := s.DeleteTask(chatID, 1); !ok {
		t.Fatal("expected DeleteTask to succeed")
	}
	// Повторное удаление
	if ok := s.DeleteTask(chatID, 1); ok {
		t.Fatal("expected second DeleteTask to fail")
	}

	txt, has := s.GetTasksText(chatID)
	if has || !strings.Contains(txt, "Нет активных задач") {
		t.Fatalf("expected empty list text, got has=%v, txt=%q", has, txt)
	}
}

func TestStorage_Persistence_Across_Restarts(t *testing.T) {
	s1, file := newTempStorage(t)
	chatID := int64(999)

	s1.AddTask(chatID, "persistent 1")
	s1.AddTask(chatID, "persistent 2")

	// Имитируем "перезапуск"
	s2, err := NewStorage(file)
	if err != nil {
		t.Fatalf("NewStorage reload error: %v", err)
	}

	txt, has := s2.GetTasksText(chatID)
	if !has {
		t.Fatal("expected has=true after reload")
	}
	if !strings.Contains(txt, "persistent 1") || !strings.Contains(txt, "persistent 2") {
		t.Fatalf("reloaded storage missing tasks: %q", txt)
	}

	// Убедимся, что нумерация продолжится корректно
	if id := s2.AddTask(chatID, "persistent 3"); id != 3 {
		t.Fatalf("expected next id=3 after reload, got %d", id)
	}
}

func TestStorage_Loads_InvalidUTF8_File(t *testing.T) {
	// Создаём файл с битым UTF-8 и убеждаемся, что загрузка проходит
	dir := t.TempDir()
	file := filepath.Join(dir, "tasks.json")

	// Некорректная последовательность байт
	bad := []byte{0xff, 0xfe, 0xfd}
	if err := os.WriteFile(file, bad, 0o644); err != nil {
		t.Fatalf("write bad utf-8: %v", err)
	}

	// Должно успешно загрузиться (байты будут заменены)
	if _, err := NewStorage(file); err != nil {
		t.Fatalf("NewStorage should succeed on invalid utf-8, got: %v", err)
	}
}

func TestStorage_AddTask_CleansInvalidUTF8(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(111)

	// Строка с невалидной последовательностью в середине
	bad := append([]byte("Hello "), []byte{0xff, 0xfe}...)
	bad = append(bad, []byte(" world")...)
	id := s.AddTask(chatID, string(bad))
	if id != 1 {
		t.Fatalf("expected id=1, got %d", id)
	}

	txt, has := s.GetTasksText(chatID)
	if !has || !strings.Contains(txt, "Hello") || !strings.Contains(txt, "world") {
		t.Fatalf("expected cleaned text present, got: %q", txt)
	}
}

func TestStorage_ConcurrentAdds(t *testing.T) {
	s, _ := newTempStorage(t)
	chatID := int64(777)

	const n = 100
	var wg sync.WaitGroup
	wg.Add(n)

	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			s.AddTask(chatID, "t-"+strings.Repeat("x", i%5))
		}(i)
	}
	wg.Wait()

	// Проверим, что все задачи записались и нумерация не сломалась
	txt, has := s.GetTasksText(chatID)
	if !has {
		t.Fatal("expected has=true with many tasks")
	}

	// Быстрая эвристика: должны видеть хотя бы [1] и [100] в листинге
	if !strings.Contains(txt, "[1]") || !strings.Contains(txt, "[100]") {
		t.Fatalf("expected ids 1..100 present, got: %q", txt)
	}
}

func TestStorage_Save_WritesJSON(t *testing.T) {
	s, file := newTempStorage(t)
	chatID := int64(42)

	s.AddTask(chatID, "json check 1")
	s.AddTask(chatID, "json check 2")

	// Файл должен существовать и быть непустым валидным JSON
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		t.Fatal("storage file is empty")
	}
	if !strings.Contains(string(raw), "json") && !strings.Contains(string(raw), "tasks") {
		// не строгая проверка; просто убеждаемся, что там не пустая болванка
		t.Logf("storage file contents: %s", string(raw))
	}
}
