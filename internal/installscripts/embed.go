package installscripts

import _ "embed"

var (
	//go:embed install.sh
	InstallSh []byte
	//go:embed install.ps1
	InstallPs1 []byte
)
