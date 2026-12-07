package billing

import "os"

func Charge(key, region string) string {
	return key + region + os.Getenv("CURRENCY")
}
