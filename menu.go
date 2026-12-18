package main

import (
	"fmt"
	"strings"
)

// The main menu, shown in a terminal when tuneformer is started without -out, -yes, -dry-run, -resources or
// -no-menu. It loops until the user starts an export or quits.

type menuChoice int

const (
	menuExport menuChoice = iota
	menuDryRun
	menuSetup
	menuTypes
	menuQuit
)

type menuItem struct {
	key, title, hint string
	choice           menuChoice
}

var menuItems = []menuItem{
	{"1", "Export Intune to Terraform", "read the tenant, write and validate the config", menuExport},
	{"2", "Dry run", "discover and write import blocks, no Terraform", menuDryRun},
	{"3", "Set up the Graph app registration", "steps and API permissions", menuSetup},
	{"4", "Exportable resource types", "what this provider can export", menuTypes},
	{"q", "Quit", "", menuQuit},
}

// showMenu decides whether to show the menu: only in a terminal, and only when no flag already says what to do.
func showMenu(u *UI, o options) bool {
	return u.tty && stdinIsTerminal() && !o.noMenu && o.out == "" && !o.yes && !o.dryRun && o.resources == ""
}

// Menu shows the main menu until the user picks an item; end of input (Ctrl-D) quits.
func (u *UI) Menu() menuChoice {
	lines := []string{u.bold(u.fg(skyBlue, "Main menu")), ""}
	width := 0
	for _, it := range menuItems {
		width = max(width, len(it.title))
	}
	for _, it := range menuItems {
		line := u.bold(u.fg(okGreen, it.key)) + "  " + u.bold(it.title)
		if it.hint != "" {
			line += strings.Repeat(" ", width-len(it.title)) + u.fg(dimGray, "  "+it.hint)
		}
		lines = append(lines, line)
	}
	u.Box(lines)
	for {
		fmt.Print("\n  " + u.fg(skyBlue, "›") + " Choose " + u.fg(dimGray, "[1-4, q]") + ": ")
		answer, err := readAnswer()
		if err != nil {
			fmt.Println()
			return menuQuit
		}
		answer = strings.ToLower(strings.TrimSpace(answer))
		for _, it := range menuItems {
			if answer == it.key || (it.choice == menuQuit && answer == "quit") {
				logf("menu: %s (%s)", it.key, it.title)
				return it.choice
			}
		}
		fmt.Print("  " + u.fg(warnAmber, "▲") + " pick 1, 2, 3, 4 or q")
	}
}

// waitForEnter pauses on an information screen before the menu comes back.
func (u *UI) waitForEnter() {
	fmt.Print("\n  " + u.fg(dimGray, "Press Enter to go back to the menu"))
	_, _ = readAnswer()
}
