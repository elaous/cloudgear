package initenv

import "os"

func init() { _ = os.Getenv("INIT_VAR") }
