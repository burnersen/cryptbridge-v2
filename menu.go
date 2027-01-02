// CryptCentral (https://github.com/burnersen/CryptCentral)
// Copyright (C) 2026 burnersen (name and origin: NOTICE.md)
// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/burnersen/CryptCentral/internal/control"
)

// The menu in the terminal and what it shows: the status of every vault
// and of streaming, the traffic in one line, and the live view.

const (
	menuProbe    = 2 * time.Second // how long a plain start waits for the running program
	trafficEvery = 2 * time.Second // the live view draws anew
	nameWidth    = 28              // columns for the name of a vault or a file
)

// menu shows the status and the choices until the user ends it.
func (c *cli) menu() error {
	for {
		st, err := c.statusOrErr()
		if err != nil {
			return err
		}
		fmt.Fprintln(c.stdout)
		c.printStatus(st)
		choices := c.menuChoices(st)
		fmt.Fprintln(c.stdout)
		for i, ch := range choices {
			fmt.Fprintf(c.stdout, "  %d) %s\n", i+1, ch.text)
		}
		fmt.Fprintf(c.stdout, "  0) %s\n", c.t("End", "Beenden"))
		fmt.Fprint(c.stdout, "\n  "+c.t("Choice (Enter: show anew): ", "Auswahl (Enter: neu anzeigen): "))
		answer, err := c.readLine()
		if err != nil || answer == "0" || strings.EqualFold(answer, "q") {
			return nil
		}
		if answer == "" {
			continue
		}
		n, err := strconv.Atoi(answer)
		if err != nil || n < 1 || n > len(choices) {
			c.out.Warn(c.t("Please type a number from the list.", "Bitte eine Zahl aus der Liste eingeben."))
			continue
		}
		// An error of one choice is shown, and the menu goes on.
		if err := choices[n-1].run(); err != nil {
			c.showError(err)
		}
	}
}

type choice struct {
	text string
	run  func() error
}

func (c *cli) menuChoices(st control.Status) []choice {
	out := []choice{{c.t("Traffic, live", "Verkehr, live"), c.traffic}}
	if st.Unlocked && len(st.Vaults) > 0 {
		out = append(out,
			choice{c.t("Switch a vault on or off", "Tresor an- oder ausschalten"), func() error { return c.pickVault(st, false) }},
			choice{c.t("Remove a vault from this computer", "Tresor von diesem Computer entfernen"), func() error { return c.pickVault(st, true) }})
	}
	if st.Remote.Set {
		if st.Remote.Paused {
			out = append(out, choice{c.t("Switch streaming on", "Streaming einschalten"), func() error { return c.setStreaming(true) }})
		} else {
			out = append(out, choice{c.t("Switch streaming off", "Streaming ausschalten"), func() error { return c.setStreaming(false) }})
		}
	}
	if c.owner != "" {
		out = append(out,
			choice{c.t("Run the setup again (change, repair)", "Setup erneut ausführen (ändern, reparieren)"), func() error { return c.runSetup() }},
			choice{c.t("Update the program", "Programm aktualisieren"), func() error { return c.runSetup("update") }},
			choice{c.t("Uninstall", "Deinstallieren"), func() error { return c.runSetup("uninstall") }})
	}
	return out
}

// pickVault lets the user choose a vault and switches or removes it.
func (c *cli) pickVault(st control.Status, remove bool) error {
	for i, v := range st.Vaults {
		fmt.Fprintf(c.stdout, "  %d) %s  %s\n", i+1, pad(v.Name, nameWidth), c.vaultState(v))
	}
	fmt.Fprint(c.stdout, "  "+c.t("Number of the vault (Enter: back): ", "Nummer des Tresors (Enter: zurück): "))
	answer, err := c.readLine()
	if err != nil || answer == "" {
		return nil
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(st.Vaults) {
		c.out.Warn(c.t("Please type a number from the list.", "Bitte eine Zahl aus der Liste eingeben."))
		return nil
	}
	v := st.Vaults[n-1]
	if remove {
		return c.remove(v)
	}
	return c.switchVault(v, v.Drive == "" && !v.AutoConnect)
}

// showError shows an error of a choice and lets the menu go on.
func (c *cli) showError(err error) {
	var ue *UserError
	if errors.As(err, &ue) {
		c.out.Error(ue.Msg)
		if ue.Hint != "" {
			c.out.Hint(ue.Hint)
		}
		return
	}
	c.out.Error(err.Error())
}

// status prints the status once.
func (c *cli) status() error {
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	c.printStatus(st)
	return nil
}

func (c *cli) printStatus(st control.Status) {
	w := c.stdout
	head := appName + " " + st.Version
	switch {
	case st.Setup:
		head += c.t(", waiting for a master password on the page", ", wartet auf ein Masterpasswort auf der Seite")
	case !st.Unlocked:
		head += c.t(", locked: unlock it on the page", ", gesperrt: auf der Seite entsperren")
	case st.Service:
		head += c.t(", runs as a service, unlocked", ", läuft als Dienst, entsperrt")
	default:
		head += c.t(", unlocked", ", entsperrt")
	}
	fmt.Fprintln(w, head)
	fmt.Fprintln(w, c.t("Page:      ", "Seite:     ")+c.pageAddress(st))
	fmt.Fprintln(w, c.t("Streaming: ", "Streaming: ")+c.streamingText(st.Remote))
	fmt.Fprintln(w, c.t("Traffic:   ", "Verkehr:   ")+c.trafficLine(st))
	if !st.Unlocked {
		return
	}
	fmt.Fprintln(w)
	if len(st.Vaults) == 0 {
		fmt.Fprintln(w, c.t("No vaults yet. Add them on the page (as the owner).", "Noch keine Tresore. Füge sie auf der Seite hinzu (als Besitzer)."))
		return
	}
	fmt.Fprintln(w, c.t("Vaults:", "Tresore:"))
	for _, v := range st.Vaults {
		fmt.Fprintf(w, "  %s  %s\n", pad(v.Name, nameWidth), c.vaultState(v))
		for _, line := range c.vaultNotes(v) {
			fmt.Fprintln(w, "      ! "+line)
		}
	}
	fmt.Fprintln(w, c.t("Add vaults and clouds on the page.", "Tresore und Clouds fügst du auf der Seite hinzu."))
}

// pageAddress: from outside when there is a host name, else on this computer.
func (c *cli) pageAddress(st control.Status) string {
	local := strings.SplitN(st.URL, "?", 2)[0]
	if len(st.Remote.Hosts) > 0 {
		return "https://" + st.Remote.Hosts[0] + "/  " + c.t("(on this computer: ", "(auf diesem Computer: ") + local + ")"
	}
	return local
}

func (c *cli) streamingText(r control.Remote) string {
	switch {
	case !r.Set:
		return c.t("not set up (Menu > Accounts for other devices on the page)", "nicht eingerichtet (Menü > Konten für andere Geräte auf der Seite)")
	case r.Paused:
		return c.t("off (switched off here; stays off after a restart)", "aus (hier ausgeschaltet; bleibt nach einem Neustart aus)")
	case !r.On:
		return c.t("not running (the log of the program says why)", "läuft nicht (das Log des Programms sagt, warum)")
	case len(r.Hosts) > 0:
		return c.t("on, WebDAV for video players at https://", "an, WebDAV für Videoplayer unter https://") + r.Hosts[0] + "/dav"
	}
	return c.t("on at ", "an unter ") + r.Address + c.t(" (WebDAV at /dav)", " (WebDAV unter /dav)")
}

// trafficLine is everything that moves in one line:
// "↑ 4.2 MB/s, 2 files on the way, 3 waiting   ↓ 18.0 MB/s".
func (c *cli) trafficLine(st control.Status) string {
	if !st.Unlocked {
		return c.t("unknown while locked", "unbekannt, solange gesperrt")
	}
	up, moving, waiting := st.Up()
	down, reading := st.Down()
	var parts []string
	if moving > 0 || waiting > 0 || up > 0 {
		s := "↑ " + c.speed(up)
		if moving > 0 {
			s += ", " + c.count(moving, "1 file on the way", "%d files on the way", "1 Datei unterwegs", "%d Dateien unterwegs")
		}
		if waiting > 0 {
			s += ", " + c.count(waiting, "1 waiting", "%d waiting", "1 wartend", "%d wartend")
		}
		parts = append(parts, s)
	}
	if reading > 0 || down > 0 {
		parts = append(parts, "↓ "+c.speed(down))
	}
	if len(parts) == 0 {
		return c.t("nothing on its way", "nichts unterwegs")
	}
	return strings.Join(parts, "   ")
}

// vaultState: on or off, where, and what it does.
func (c *cli) vaultState(v control.Vault) string {
	var s string
	switch v.DriveState {
	case "connected":
		s = c.t("on   ", "an   ") + c.home(v.Drive)
	case "reconnecting":
		s = c.t("on, connecting again", "an, verbindet neu")
	case "waiting":
		s = c.t("on, waiting for its folder", "an, wartet auf seinen Ordner")
	case "problem":
		s = c.t("on, did not connect", "an, nicht verbunden")
	default:
		if v.Drive != "" {
			s = c.t("on   ", "an   ") + c.home(v.Drive)
		} else {
			s = c.t("off", "aus")
		}
	}
	extra := []string{v.Where}
	if v.Space != nil && v.Space.Free >= 0 {
		extra = append(extra, c.size(v.Space.Free)+c.t(" free", " frei"))
	}
	return s + "   (" + strings.Join(extra, ", ") + ")"
}

// vaultNotes are the problems of a vault, one per line.
func (c *cli) vaultNotes(v control.Vault) []string {
	var out []string
	if p := v.DriveProblem; p != nil {
		out = append(out, c.say(p.Msg, p.Args)+" "+c.say(p.Hint, p.Args))
	}
	if n := v.Uploads.Failed; n > 0 {
		out = append(out, c.count(n, "1 file could not be uploaded, trying again", "%d files could not be uploaded, trying again",
			"1 Datei konnte nicht hochgeladen werden, neuer Versuch läuft", "%d Dateien konnten nicht hochgeladen werden, neuer Versuch läuft"))
	}
	if v.Uploads.CacheFull {
		out = append(out, c.t("the disk of the cache is full", "die Platte des Caches ist voll"))
	}
	return out
}

// traffic shows what goes up and down, drawn anew every two seconds, until
// a key is pressed. Without a terminal it is shown once.
func (c *cli) traffic() error {
	st, err := c.statusOrErr()
	if err != nil {
		return err
	}
	fd := int(os.Stdin.Fd())
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		c.drawTraffic(c.stdout, st, "\n")
		return nil
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		c.drawTraffic(c.stdout, st, "\n")
		return nil
	}
	defer term.Restore(fd, old) //nolint:errcheck // the terminal is given back as well as it goes
	key := make(chan struct{})
	go func() {
		b := make([]byte, 1)
		_, _ = os.Stdin.Read(b) // ignore: any byte, or an end, means back
		close(key)
	}()
	fmt.Fprint(c.stdout, "\x1b[?25l\x1b[2J") // hide the cursor, clear once
	defer fmt.Fprint(c.stdout, "\x1b[?25h\r\n")
	tick := time.NewTicker(trafficEvery)
	defer tick.Stop()
	for {
		fmt.Fprint(c.stdout, "\x1b[H")
		c.drawTraffic(c.stdout, st, "\x1b[K\r\n")
		fmt.Fprint(c.stdout, "\x1b[J")
		select {
		case <-key:
			return nil
		case <-c.ctx.Done():
			return nil
		case <-tick.C:
		}
		if st, err = c.statusOrErr(); err != nil {
			return err
		}
	}
}

// drawTraffic writes the view; nl ends each line (raw terminals need
// "\r\n", and an erase of the rest of the line).
func (c *cli) drawTraffic(w io.Writer, st control.Status, nl string) {
	line := func(s string) { fmt.Fprint(w, s+nl) }
	line(appName + c.t(": traffic with the clouds   ", ": Verkehr mit den Clouds   ") + time.Now().Format("15:04:05"))
	line("")
	up, _, _ := st.Up()
	down, _ := st.Down()
	line(c.t("In total now:  ↑ up ", "Gesamt jetzt:  ↑ hoch ") + c.speed(up) + c.t("   ↓ down ", "   ↓ runter ") + c.speed(down))
	if !st.Unlocked {
		line("")
		line(c.t("The program is locked: unlock it on the page.", "Das Programm ist gesperrt: entsperre es auf der Seite."))
	}
	for _, v := range st.Vaults {
		line("")
		line(v.Name + " (" + v.Where + ")")
		if !v.Open {
			line("  " + c.t("not open (switched off or not used since the start)", "nicht offen (aus oder seit dem Start nicht benutzt)"))
			continue
		}
		vUp := 0.0
		for _, t := range v.Transfers {
			vUp += t.Speed
		}
		if v.Uploads.Pending() == 0 && len(v.Downloads) == 0 {
			line("  " + c.t("quiet", "ruhig"))
		}
		if v.Uploads.Pending() > 0 {
			var what []string
			if v.Uploads.Writing > 0 {
				what = append(what, c.count(v.Uploads.Writing, "1 file", "%d files", "1 Datei", "%d Dateien"))
			}
			if v.Uploads.Waiting > 0 {
				what = append(what, c.count(v.Uploads.Waiting, "1 waiting", "%d waiting", "1 wartet", "%d warten"))
			}
			line("  ↑ " + c.t("Uploading  ", "Lädt hoch  ") + c.speed(vUp) + "   " + strings.Join(what, ", "))
			for _, t := range v.Transfers {
				line("      ↑ " + c.transferRow(t.Name, t.Percent, t.Bytes, t.Size, t.Speed))
			}
		}
		if len(v.Downloads) > 0 {
			vDown := 0.0
			for _, t := range v.Downloads {
				vDown += t.Speed
			}
			line("  ↓ " + c.t("Downloading  ", "Lädt runter  ") + c.speed(vDown) + "   " +
				c.count(len(v.Downloads), "1 file", "%d files", "1 Datei", "%d Dateien"))
			for _, t := range v.Downloads {
				line("      ↓ " + c.transferRow(t.Name, t.Percent, t.Bytes, t.Size, t.Speed))
			}
		}
		for _, n := range c.vaultNotes(v) {
			line("  ! " + n)
		}
	}
	line("")
	line(c.t("Any key: back", "Beliebige Taste: zurück"))
}

func (c *cli) transferRow(name string, percent int, done, size int64, speed float64) string {
	of := c.t(" of ", " von ")
	if size <= 0 {
		return pad(lastPart(name), nameWidth) + "  " + c.size(done) + "   " + c.speed(speed)
	}
	return fmt.Sprintf("%s  %3d %%  %9s%s%9s   %s", pad(lastPart(name), nameWidth), percent, c.size(done), of, c.size(size), c.speed(speed))
}

// count picks the text for one or for n (with %d), in the language.
func (c *cli) count(n int, one, many, oneDE, manyDE string) string {
	if c.de {
		one, many = oneDE, manyDE
	}
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// size is a number of bytes for people: 1.0 GB, 812.4 MB (decimal, as the
// clouds count). German writes a comma.
func (c *cli) size(b int64) string {
	units := []string{"B", "kB", "MB", "GB", "TB", "PB"}
	f := float64(b)
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	s := fmt.Sprintf("%.1f %s", f, units[i])
	if i == 0 {
		s = fmt.Sprintf("%d B", b)
	}
	if c.de {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

func (c *cli) speed(bps float64) string {
	if bps < 1 {
		return c.size(0) + "/s"
	}
	return c.size(int64(bps)) + "/s"
}

// lastPart is the name of a file without its folders.
func lastPart(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// pad cuts or fills s to n columns (runes; wide characters count as one).
func pad(s string, n int) string {
	if utf8.RuneCountInString(s) > n {
		r := []rune(s)
		return string(r[:n-1]) + "…"
	}
	return s + strings.Repeat(" ", n-utf8.RuneCountInString(s))
}
