package launch

import "os/exec"

func openBrowser(u string) error { return start(exec.Command("/usr/bin/open", u)) }
