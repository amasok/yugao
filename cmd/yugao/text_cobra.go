package main

import (
	"github.com/amasok/yugao/internal/i18n"
	"github.com/spf13/cobra"
)

// cobra's own words (the usage's headings, -h and --version, help and completion) are
// put in Japanese when the language is Japanese, and left as cobra writes them in English
// (Issue #46, openspec/changes/archive/2026-12-20-i18n/design.md 4.7). cobra's errors on arguments (unknown
// flag, ...) stay in English.

// localizeCobra puts cobra's words of root and all its commands in l. It is called once
// every command is added.
func localizeCobra(root *cobra.Command, l i18n.Lang) {
	if l != i18n.Ja {
		return
	}
	root.SetUsageTemplate(tUsageTemplate.In(l))
	// help and completion are made now (cobra would make them on Execute) to be given
	// their words; Execute keeps the ones there are.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	for _, c := range root.Commands() {
		switch c.Name() {
		case "help":
			c.Short, c.Long = tHelpShort.In(l), tHelpLong.In(l)
		case "completion":
			c.Short, c.Long = tCompletionShort.In(l), tCompletionLong.In(l)
			for _, s := range c.Commands() {
				s.Short = tCompletionShellShort.F(l, s.Name())
				if f := s.Flags().Lookup("no-descriptions"); f != nil {
					f.Usage = tCompletionNoDesc.In(l)
				}
			}
		}
	}
	if root.Version != "" && root.Flags().Lookup("version") == nil {
		usage := tVersionFor.F(l, root.DisplayName())
		if root.Flags().ShorthandLookup("v") == nil { // as cobra's InitDefaultVersionFlag
			root.Flags().BoolP("version", "v", false, usage)
		} else {
			root.Flags().Bool("version", false, usage)
		}
		_ = root.Flags().SetAnnotation("version", cobra.FlagSetByCobraAnnotation, []string{"true"})
	}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Flags().Lookup("help") == nil {
			c.Flags().BoolP("help", "h", false, tHelpFor.F(l, c.DisplayName()))
			_ = c.Flags().SetAnnotation("help", cobra.FlagSetByCobraAnnotation, []string{"true"})
		}
		for _, s := range c.Commands() {
			walk(s)
		}
	}
	walk(root)
}

var (
	// tUsageTemplate is cobra's usage template (cobra v1.10's defaultUsageTemplate), its
	// headings in Japanese.
	tUsageTemplate = i18n.New(`使い方:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

別名:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

例:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

コマンド:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

ほかのコマンド:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

フラグ:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

全体のフラグ:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

ほかのヘルプ:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

コマンドの詳しい説明は "{{.CommandPath}} [command] --help" で出します。{{end}}
`, `Usage:{{if .Runnable}}
  {{.UseLine}}{{end}}{{if .HasAvailableSubCommands}}
  {{.CommandPath}} [command]{{end}}{{if gt (len .Aliases) 0}}

Aliases:
  {{.NameAndAliases}}{{end}}{{if .HasExample}}

Examples:
{{.Example}}{{end}}{{if .HasAvailableSubCommands}}{{$cmds := .Commands}}{{if eq (len .Groups) 0}}

Available Commands:{{range $cmds}}{{if (or .IsAvailableCommand (eq .Name "help"))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{else}}{{range $group := .Groups}}

{{.Title}}{{range $cmds}}{{if (and (eq .GroupID $group.ID) (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{if not .AllChildCommandsHaveGroup}}

Additional Commands:{{range $cmds}}{{if (and (eq .GroupID "") (or .IsAvailableCommand (eq .Name "help")))}}
  {{rpad .Name .NamePadding }} {{.Short}}{{end}}{{end}}{{end}}{{end}}{{end}}{{if .HasAvailableLocalFlags}}

Flags:
{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasAvailableInheritedFlags}}

Global Flags:
{{.InheritedFlags.FlagUsages | trimTrailingWhitespaces}}{{end}}{{if .HasHelpSubCommands}}

Additional help topics:{{range .Commands}}{{if .IsAdditionalHelpTopicCommand}}
  {{rpad .CommandPath .CommandPathPadding}} {{.Short}}{{end}}{{end}}{{end}}{{if .HasAvailableSubCommands}}

Use "{{.CommandPath}} [command] --help" for more information about a command.{{end}}
`)

	tHelpFor    = i18n.New("%s のヘルプ", "help for %s")
	tVersionFor = i18n.New("%s の版", "version for %s")

	tHelpShort = i18n.New("どのコマンドのヘルプも出す", "Help about any command")
	tHelpLong  = i18n.New(`どのコマンドのヘルプも出します。
詳しくは yugao help [コマンドの道筋] を動かしてください。`,
		`Help provides help for any command in the application.
Simply type yugao help [path to command] for full details.`)

	tCompletionShort = i18n.New("シェルの補完のスクリプトを出す", "Generate the autocompletion script for the specified shell")
	tCompletionLong  = i18n.New(`指定したシェルのための、yugao の補完のスクリプトを出します。
出したスクリプトの使い方は、それぞれのサブコマンドのヘルプを見てください。
`, `Generate the autocompletion script for yugao for the specified shell.
See each sub-command's help for details on how to use the generated script.
`)
	tCompletionShellShort = i18n.New("%s の補完のスクリプトを出す", "Generate the autocompletion script for %s")
	tCompletionNoDesc     = i18n.New("補完の説明を出さない", "disable completion descriptions")
)
