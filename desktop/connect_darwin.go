package main

import "os/exec"

func openSetupFeatures() bool { return false }

func openSetupURL(url string) bool {
	return setupCommand(exec.Command("/usr/bin/open", url))
}

func revealFirefoxZip(path string) bool {
	return setupCommand(exec.Command("/usr/bin/open", "-R", path))
}
