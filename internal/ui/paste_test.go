package ui

import "testing"

// Вставка из буфера обмена берёт первую строку, убирает пробелы по краям и уважает фильтр и предел длины поля.
func TestTextFieldPaste(t *testing.T) {
	ip := TextField{Max: 40, Allowed: func(r rune) bool { return r != ' ' }}
	ip.paste("  26.14.2.7:27015 \r\nвторая строка")
	if ip.Text != "26.14.2.7:27015" {
		t.Errorf("вставка IP: %q", ip.Text)
	}
	ip.paste("")
	if ip.Text != "26.14.2.7:27015" {
		t.Errorf("пустая вставка изменила поле: %q", ip.Text)
	}
	short := TextField{Text: "26.", Max: 8}
	short.paste("14.2.7.1234")
	if short.Text != "26.14.2." {
		t.Errorf("предел длины: %q", short.Text)
	}
	port := TextField{Max: 5, Allowed: func(r rune) bool { return r >= '0' && r <= '9' }}
	port.paste("27a0\t15")
	if port.Text != "27015" {
		t.Errorf("фильтр символов: %q", port.Text)
	}
}

// Имя игрока в настройках очищается при загрузке и по умолчанию пустое.
func TestPlayerNameSetting(t *testing.T) {
	if DefaultSettings().PlayerName != "" {
		t.Error("по умолчанию имя пустое")
	}
	s := Settings{WinW: 1600, WinH: 900, PlayerName: "  Ива\t\x00Петрова  очень длинное продолжение имени "}
	s.normalize()
	if s.PlayerName != "Ива Петрова очень дл" {
		t.Errorf("очищенное имя: %q", s.PlayerName)
	}
}
