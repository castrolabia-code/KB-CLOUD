package files

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"

	"github.com/castrolabia-code/kb-cloud/apps/server/internal/storage"
)

// Storage of encrypted vault blobs (ADR-0033). The vault package encrypts;
// this layer only keeps ciphertext inside the area, under the reserved folder
// .kbcloud-vault/<userID>/, through os.Root, with quota accounting. Nothing here
// ever sees a key or plaintext.

// ErrVaultBlob reports a blob whose on-disk length disagrees with the database.
var ErrVaultBlob = errors.New("vault blob is damaged or missing")

func vaultParts(userID, id, ext string) []string {
	return []string{storage.VaultDirName, userID, id + ext}
}

// vaultDir creates .kbcloud-vault/<userID> if needed, refusing links.
func vaultDir(root *os.Root, userID string) error {
	for _, p := range [][]string{{storage.VaultDirName}, {storage.VaultDirName, userID}} {
		rel := osPath(p)
		if err := root.Mkdir(rel, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return mapErr(err)
		}
		if fi, err := root.Lstat(rel); err != nil || !fi.IsDir() || storage.IsLinkLike(fi) {
			return storage.ErrLinkNotAllowed
		}
	}
	return nil
}

// VaultAppend writes data at offset of the blob being uploaded (a ".part"),
// durably, counting it to the user's quota. A longer leftover from an
// interrupted write is cut back to offset first.
func (s *Service) VaultAppend(ctx context.Context, a Actor, areaID, id string, offset int64, data []byte) error {
	root, area, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := vaultDir(root, a.ID); err != nil {
		return err
	}
	parts := vaultParts(a.ID, id, ".part")
	release, err := s.reserve(ctx, area, a.ID, int64(len(data)))
	if err != nil {
		return err
	}
	defer release()
	flags := os.O_WRONLY
	if offset == 0 {
		flags |= os.O_CREATE
	}
	f, err := root.OpenFile(osPath(parts), flags, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrVaultBlob
		}
		return mapErr(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.Size() < offset {
		return ErrVaultBlob
	}
	if fi.Size() > offset {
		if err := f.Truncate(offset); err != nil {
			return err
		}
	}
	if _, err := f.WriteAt(data, offset); err != nil {
		_ = f.Truncate(offset)
		return mapErr(err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Truncate(offset)
		return err
	}
	grew := offset + int64(len(data)) - fi.Size()
	if err := s.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO file_usage(area_id,path_key,user_id,size_bytes) VALUES(?,?,?,?)
			ON CONFLICT(area_id,path_key) DO UPDATE SET user_id=excluded.user_id, size_bytes=excluded.size_bytes`,
			areaID, pathKey(parts), a.ID, offset+int64(len(data))); err != nil {
			return err
		}
		return addDelta(ctx, tx, areaID, grew)
	}); err != nil {
		s.warn("quota: vault accounting failed", "area", areaID, "err", err)
	}
	return nil
}

// VaultCommit turns a fully written ".part" into the final blob.
func (s *Service) VaultCommit(ctx context.Context, areaID, userID, id string, size int64) error {
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return err
	}
	defer root.Close()
	from, to := vaultParts(userID, id, ".part"), vaultParts(userID, id, ".kbv")
	fi, err := root.Lstat(osPath(from))
	if err != nil || fi.Size() != size || !fi.Mode().IsRegular() {
		return ErrVaultBlob
	}
	if err := root.Rename(osPath(from), osPath(to)); err != nil {
		return mapErr(err)
	}
	s.movePrefix(ctx, areaID, pathKey(from), pathKey(to))
	return nil
}

// VaultOpen opens a finished blob for reading.
func (s *Service) VaultOpen(ctx context.Context, areaID, userID, id string) (*os.File, error) {
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if fi, err := root.Lstat(osPath(vaultParts(userID, id, ".kbv"))); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrVaultBlob
	}
	f, err := root.Open(osPath(vaultParts(userID, id, ".kbv")))
	if err != nil {
		return nil, ErrVaultBlob
	}
	return f, nil
}

// VaultRemove deletes a blob (finished or partial) at its owner's request.
func (s *Service) VaultRemove(ctx context.Context, areaID, userID, id string) error {
	root, _, err := s.Storage.OpenRoot(ctx, areaID)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, ext := range []string{".part", ".kbv"} {
		parts := vaultParts(userID, id, ext)
		fi, err := root.Lstat(osPath(parts))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !fi.Mode().IsRegular() {
			return ErrVaultBlob
		}
		if err := root.Remove(osPath(parts)); err != nil {
			return mapErr(err)
		}
		s.dropPrefix(ctx, areaID, pathKey(parts), fi.Size())
	}
	return nil
}

// CheckVaultArea reports whether the actor may keep a vault in the area: it
// needs write access to the folder chosen (the blobs live at the area root,
// hidden, and count to the actor's quota).
func (s *Service) CheckVaultArea(ctx context.Context, a Actor, areaID, rel string) error {
	return s.CheckWritableFolder(ctx, a, areaID, rel)
}
