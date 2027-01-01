//go:build dstask_integration

package dstask

import (
	"os"
	"time"
)

// Pin the rollout clock in the integration binary, not task timestamps or due dates.
func init() {
	date := os.Getenv("DSTASK_TEST_DATE")
	if date == "" {
		date = "2027-07-31"
	}
	now, err := time.ParseInLocation(time.DateOnly, date, time.Local)
	if err != nil {
		panic(err)
	}
	migrationNow = func() time.Time { return now }
}
