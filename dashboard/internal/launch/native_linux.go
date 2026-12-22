package launch

import "os/exec"

func openBrowser(u string) error { return start(exec.Command("xdg-open", u)) }

func openChrome(u string) error { return start(exec.Command("google-chrome", u)) }
