package main

import "strings"

func isTeamSyncInvocation(args []string) bool {
	for _, arg := range args {
		if strings.HasPrefix(arg, "--") {
			if arg == "--json" || arg == "--verbose" {
				continue
			}
			return false
		}
		return false
	}
	return true
}

func isTeamDoctorInvocation(args []string) bool {
	for _, arg := range args {
		switch strings.TrimSpace(arg) {
		case "", "--fix", "--json", "--verbose":
			continue
		default:
			return false
		}
	}
	return true
}
