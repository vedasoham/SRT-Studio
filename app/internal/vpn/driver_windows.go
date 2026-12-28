//go:build windows

package vpn

// importOpenVPN: Windows keeps only the file's text (Bundle); there is nothing to register.
func importOpenVPN(file string) (Imported, error) { return Imported{}, nil }

// Prepare: Windows starts the profile from its Config; nothing to do first.
func Prepare(p *Profile) (changed bool, err error) { return false, nil }
