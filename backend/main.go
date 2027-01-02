package main

import (
	"fmt"
	"os"
)

func main() {
	configureLogTimezone()
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var code int
	switch cmd {
	case "daemon":
		code = cmdDaemon(args)
	case "trace":
		code = cmdTrace(args)
	case "status":
		code = cmdStatus(args)
	case "config":
		code = cmdConfig(args)
	case "hosts":
		code = cmdHosts(args)
	case "rules":
		code = cmdRules(args)
	case "subscriptions":
		code = cmdSubscriptions(args)
	case "app-exclude":
		code = cmdAppExclude(args)
	case "backup":
		code = cmdBackup(args)
	case "dns":
		if len(args) > 1 && args[0] == "test" {
			code = cmdDNSTest(args[1:])
		} else {
			printJSON(map[string]any{"ok": false, "error": "usage: dns test SERVER..."})
			code = 1
		}
	case "clean":
		code = cmdClean(args)
	case "logs":
		code = cmdLogs(args)
	case "firewall":
		code = cmdFirewall(args)
	case "version":
		printJSON(map[string]any{"ok": true, "version": Version})
		code = 0
	case "help", "-h", "--help":
		usage()
		code = 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", cmd)
		usage()
		code = 2
	}
	os.Exit(code)
}

func usage() {
	fmt.Fprintln(os.Stderr, `NoAd backend
Usage:
  noad daemon [--data-dir DIR] [--module-dir DIR]
  noad status
  noad config get KEY | config set KEY VALUE
  noad hosts build [--fetch|--offline] | hosts count
  noad rules get | rules install --custom-hosts F --allowlist F
  noad subscriptions get | subscriptions set FILE
  noad app-exclude get | app-exclude set FILE
  noad backup export FILE | backup preview FILE | backup import FILE
  noad dns test SERVER...
  noad clean [--dry-run] [--human]
  noad logs list | logs tail --file NAME [--lines N] | logs bundle [--lines N]
  noad firewall cleanup
Environment:
  NOAD_DATA_DIR    (default /data/adb/noad)
  NOAD_MODULE_DIR  (default /data/adb/modules/noad)`)
}
