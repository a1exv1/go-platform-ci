// Package progress — строка о скачивании инструмента в stderr: в терминале полоса прогресса
// в одну строку, вне терминала — строка начала и строка итога (лог CI не засоряется).
package progress

import (
	"fmt"
	"io"
	"os"
	"time"
)

// interval — не чаще этого строка в терминале перерисовывается.
const interval = 100 * time.Millisecond

// prefix — начало строк вне полосы: по нему видно, какая команда пишет.
const prefix = "platform-ci tool: "

// clearLine — возврат каретки и очистка строки терминала.
const clearLine = "\r\x1b[K"

// IsTerminal сообщает, рисовать ли полосу в w: w — терминал, и окружение не просит простой вывод
// (CI, NO_COLOR, TERM=dumb). Терминал — символьное устройство, отличное от os.DevNull: так
// определяется без ioctl и без зависимостей.
func IsTerminal(w io.Writer, getenv func(string) string) bool {
	return terminal(w, getenv, isDevice)
}

func terminal(w io.Writer, getenv func(string) string, device func(io.Writer) bool) bool {
	if getenv("CI") != "" || getenv("NO_COLOR") != "" || getenv("TERM") == "dumb" {
		return false
	}
	return device(w)
}

func isDevice(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	if null, err := os.Stat(os.DevNull); err == nil && os.SameFile(fi, null) {
		return false
	}
	return true
}

// Options — что и как показывать.
type Options struct {
	// Name, Version — инструмент и версия.
	Name, Version string
	// Total — размер в байтах; меньше нуля — неизвестен (нет Content-Length).
	Total int64
	// TTY — рисовать полосу (см. IsTerminal).
	TTY bool
	// Now — часы; по умолчанию time.Now.
	Now func() time.Time
}

// Reporter считает скачанные байты (io.Writer) и пишет строки о скачивании.
// Ровно один из Done и Abort завершает вывод; повторные вызовы ничего не пишут.
type Reporter struct {
	w        io.Writer
	o        Options
	start    time.Time
	drawn    time.Time
	done     int64
	finished bool
}

// Start пишет строку начала (вне терминала) или первую полосу (в терминале).
func Start(w io.Writer, o Options) *Reporter {
	if o.Now == nil {
		o.Now = time.Now
	}
	r := &Reporter{w: w, o: o, start: o.Now()}
	if o.TTY {
		r.draw()
	} else {
		size := ""
		if o.Total >= 0 {
			size = ", " + mb(o.Total) + " МБ"
		}
		_, _ = fmt.Fprintf(w, "%sскачиваю %s %s%s\n", prefix, o.Name, o.Version, size)
	}
	return r
}

// Write считает байты и в терминале перерисовывает полосу не чаще interval.
func (r *Reporter) Write(p []byte) (int, error) {
	r.done += int64(len(p))
	if r.o.TTY && !r.finished && r.o.Now().Sub(r.drawn) >= interval {
		r.draw()
	}
	return len(p), nil
}

// Restart начинает счёт заново: повторная попытка скачивания (размер мог стать известен).
func (r *Reporter) Restart(total int64) {
	r.done, r.o.Total = 0, total
	if r.o.TTY && !r.finished {
		r.draw()
	}
}

// Done заменяет полосу итогом: «<имя> <версия> — скачан и проверен, N МБ, T с».
func (r *Reporter) Done() {
	if r.finished {
		return
	}
	r.finished = true
	lead := ""
	if r.o.TTY {
		lead = clearLine
	}
	secs := r.o.Now().Sub(r.start).Seconds()
	_, _ = fmt.Fprintf(r.w, "%s%s%s %s — скачан и проверен, %s МБ, %.1f с\n", lead, prefix, r.o.Name, r.o.Version, mb(r.done), secs)
}

// Abort стирает полосу (в терминале): за ней последует текст ошибки, а не половина строки.
func (r *Reporter) Abort() {
	if r.finished {
		return
	}
	r.finished = true
	if r.o.TTY {
		_, _ = io.WriteString(r.w, clearLine)
	}
}

func (r *Reporter) draw() {
	r.drawn = r.o.Now()
	if r.o.Total < 0 {
		_, _ = fmt.Fprintf(r.w, "%s%s %s  %s МБ", clearLine, r.o.Name, r.o.Version, mb(r.done))
		return
	}
	pct := int64(100)
	if r.o.Total > 0 {
		pct = min(100, r.done*100/r.o.Total)
	}
	_, _ = fmt.Fprintf(r.w, "%s%s %s  %s/%s МБ %3d%%", clearLine, r.o.Name, r.o.Version, mb(r.done), mb(r.o.Total), pct)
}

// Source — строка перед сборкой инструмента из исходников (go run): она идёт минуты.
func Source(w io.Writer, name, version string) {
	_, _ = fmt.Fprintf(w, "%sсобираю %s %s из исходников, это займёт минуты\n", prefix, name, version)
}

func mb(n int64) string { return fmt.Sprintf("%.1f", float64(n)/(1<<20)) }
