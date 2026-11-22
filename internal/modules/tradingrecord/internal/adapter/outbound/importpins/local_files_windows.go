package importpins

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

func openInstallationDirectory(ctx context.Context, path string) (installationDirectory, error) {
	volume := filepath.VolumeName(path)
	if !absoluteLocalPath(path) || len(volume) != 2 || volume[1] != ':' {
		return nil, ErrSupplyIO
	}
	rootName, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil || windows.GetDriveType(rootName) == windows.DRIVE_REMOTE {
		return nil, ErrSupplyIO
	}
	handle, err := windows.CreateFile(rootName, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, ErrSupplyIO
	}
	current := os.NewFile(uintptr(handle), volume+`\`)
	if err := checkWindowsFile(current, true); err != nil {
		_ = current.Close()
		return nil, err
	}
	for _, component := range strings.Split(strings.TrimPrefix(path[len(volume):], `\`), `\`) {
		if component == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			_ = current.Close()
			return nil, err
		}
		next, openErr := openWindowsComponent(current, component, true)
		closeErr := current.Close()
		if openErr != nil || closeErr != nil {
			if next != nil {
				_ = next.Close()
			}
			return nil, ErrSupplyIO
		}
		current = next
	}
	return &localDirectory{file: current}, nil
}

func openWindowsComponent(parent *os.File, name string, directory bool) (*os.File, error) {
	if !localComponent(name) {
		return nil, ErrSupplyIO
	}
	objectName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return nil, ErrSupplyIO
	}
	attributes := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(parent.Fd()), ObjectName: objectName,
		Attributes: windows.OBJ_CASE_INSENSITIVE}
	attributes.Length = uint32(unsafe.Sizeof(attributes))
	options := uint32(windows.FILE_SYNCHRONOUS_IO_NONALERT | windows.FILE_OPEN_REPARSE_POINT)
	if directory {
		options |= windows.FILE_DIRECTORY_FILE
	} else {
		options |= windows.FILE_NON_DIRECTORY_FILE
	}
	var handle windows.Handle
	err = windows.NtCreateFile(&handle, windows.FILE_GENERIC_READ, &attributes, &windows.IO_STATUS_BLOCK{}, nil,
		windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		windows.FILE_OPEN, options, 0, 0)
	if err != nil {
		return nil, ErrSupplyIO
	}
	file := os.NewFile(uintptr(handle), name)
	if err := checkWindowsFile(file, directory); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func checkWindowsFile(file *os.File, directory bool) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return ErrSupplyIO
	}
	kind, err := windows.GetFileType(windows.Handle(file.Fd()))
	if err != nil || kind != windows.FILE_TYPE_DISK || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return ErrSupplyIO
	}
	return nil
}

func (d *localDirectory) OpenRegular(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return openWindowsComponent(d.file, name, false)
}
