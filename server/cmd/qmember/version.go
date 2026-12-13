package main

import (
	"fmt"
	"io"
	"runtime"

	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/version"
)

func cmdVersion(stdout io.Writer) int {
	fmt.Fprintf(stdout, "qmember %s (api %s, sidecar %s, index schema %d, %s %s/%s)\n",
		version.Version, version.APIVersion, sidecar.SchemaMemoryV1, index.Latest(),
		runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return 0
}
