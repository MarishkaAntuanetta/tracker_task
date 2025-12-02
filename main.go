package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tg "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func main() {
	token := os.Getenv("BOT_TOKEN")
	if token == "" {
		log.Fatal("Ошибка: не задана переменная окружения BOT_TOKEN")
	}

	const tasksFile = "/data/tasks.json"

	// Убедимся, что директория существует
	if err := os.MkdirAll(filepath.Dir(tasksFile), 0755); err != nil {
		log.Fatalf("Не удалось создать директорию для хранилища: %v", err)
	}

	storage, err := NewStorage(tasksFile)
	if err != nil {
		log.Fatal("Не удалось загрузить хранилище:", err)
	}

	bot, err := tg.NewBotAPI(token)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Бот @%s запущен", bot.Self.UserName)

	u := tg.NewUpdate(0)
	u.Timeout = 60
	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		if update.Message != nil {
			handleMessage(bot, storage, update)
		} else if update.CallbackQuery != nil {
			handleCallback(bot, storage, update)
		}
	}
}

func getDisplayName(user *tg.User) string {
	if user == nil {
		return "друг"
	}
	if user.FirstName != "" {
		return user.FirstName
	}
	if user.UserName != "" {
		return user.UserName
	}
	return "друг"
}

func handleMessage(bot *tg.BotAPI, storage *Storage, update tg.Update) {
	msg := update.Message
	if msg == nil || msg.Text == "" {
		return
	}
	chatID := msg.Chat.ID
	text := strings.TrimSpace(msg.Text)

	// Обрезаем @username у команд в группах
	if strings.HasPrefix(text, "/") {
		if sp := strings.IndexByte(text, '@'); sp != -1 {
			if end := strings.IndexByte(text, ' '); end == -1 || sp < end {
				text = text[:sp] + text[end:]
				text = strings.TrimSpace(text)
			}
		}
	}

	fields := strings.Fields(text)
	if msg.From != nil {
		log.Printf("[%s] %d: %s", msg.From.UserName, msg.From.ID, text)
	} else {
		log.Printf("[unknown] %d: %s", chatID, text)
	}

	switch cmd := fields[0]; cmd {
	case "/start":
		name := getDisplayName(msg.From)
		reply := fmt.Sprintf(
			"Привет, %s! 👋 Я — бот для задач.\n\n"+
				"Команды:\n"+
				"📝 /задача <описание>\n"+
				"📋 /список\n"+
				"✅ /выполнить <номер>\n"+
				"🗑️ /удалить <номер>", name)
		bot.Send(tg.NewMessage(chatID, reply))

	case "/задача":
		if len(fields) < 2 {
			bot.Send(tg.NewMessage(chatID, "❌ Описание задачи не может быть пустым."))
			return
		}
		taskText := strings.Join(fields[1:], " ")
		if id := storage.AddTask(chatID, taskText); id > 0 {
			bot.Send(tg.NewMessage(chatID, fmt.Sprintf("✅ Задача #%d добавлена!", id)))
		} else {
			bot.Send(tg.NewMessage(chatID, "❌ Не удалось добавить задачу."))
		}

	case "/список":
		text, has := storage.GetTasksText(chatID)
		msgToSend := tg.NewMessage(chatID, text)
		if has {
			keyboard := tg.NewInlineKeyboardMarkup(
				tg.NewInlineKeyboardRow(
					tg.NewInlineKeyboardButtonData("🔄 Обновить", "refresh"),
				),
			)
			msgToSend.ReplyMarkup = &keyboard
		}
		bot.Send(msgToSend)

	case "/выполнить":
		if len(fields) != 2 {
			bot.Send(tg.NewMessage(chatID, "❌ Укажите номер задачи. Пример: /выполнить 1"))
			return
		}
		id, err := strconv.Atoi(fields[1])
		if err != nil || id <= 0 {
			bot.Send(tg.NewMessage(chatID, "❌ Номер задачи должен быть положительным числом."))
			return
		}
		if storage.MarkDone(chatID, id) {
			bot.Send(tg.NewMessage(chatID, fmt.Sprintf("✅ Задача #%d выполнена! 🎉", id)))
		} else {
			bot.Send(tg.NewMessage(chatID, fmt.Sprintf("❌ Задача #%d не найдена.", id)))
		}

	case "/удалить":
		if len(fields) != 2 {
			bot.Send(tg.NewMessage(chatID, "❌ Укажите номер задачи. Пример: /удалить 1"))
			return
		}
		id, err := strconv.Atoi(fields[1])
		if err != nil || id <= 0 {
			bot.Send(tg.NewMessage(chatID, "❌ Номер задачи должен быть положительным числом."))
			return
		}
		if storage.DeleteTask(chatID, id) {
			bot.Send(tg.NewMessage(chatID, fmt.Sprintf("🗑️ Задача #%d удалена.", id)))
		} else {
			bot.Send(tg.NewMessage(chatID, fmt.Sprintf("❌ Задача #%d не найдена.", id)))
		}

	default:
		bot.Send(tg.NewMessage(chatID, "🤔 Неизвестная команда. Используй /start, чтобы увидеть список."))
	}
}

func handleCallback(bot *tg.BotAPI, storage *Storage, update tg.Update) {
	cb := update.CallbackQuery
	if cb == nil {
		return
	}

	// Подтверждаем callback немедленно
	bot.Request(tg.NewCallback(cb.ID, ""))

	// Защита от паники, если cb.Message == nil
	if cb.Message == nil {
		return
	}

	chatID := cb.Message.Chat.ID
	messageID := cb.Message.MessageID
	data := cb.Data

	if data == "refresh" {
		text, has := storage.GetTasksText(chatID)
		edit := tg.NewEditMessageText(chatID, messageID, text)
		if has {
			kb := tg.NewInlineKeyboardMarkup(
				tg.NewInlineKeyboardRow(
					tg.NewInlineKeyboardButtonData("🔄 Обновить", "refresh"),
				),
			)
			edit.ReplyMarkup = &kb
		}
		bot.Send(edit)
	}
}
