// Package notify отправляет найденные варианты в Telegram.
package notify

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Telegram отправляет сообщение через Bot API.
func Telegram(token string, chatID int64, text string) error {
	if token == "" || chatID == 0 {
		return fmt.Errorf("telegram: не заданы token или chat_id")
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)

	form := url.Values{}
	form.Set("chat_id", fmt.Sprint(chatID))
	form.Set("text", text)
	form.Set("disable_web_page_preview", "true")

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.PostForm(endpoint, form)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var r struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(body, &r); err == nil && !r.OK {
		return fmt.Errorf("telegram: %s", strings.TrimSpace(string(body)))
	}
	return nil
}
