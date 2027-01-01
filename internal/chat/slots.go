package chat

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/9theresa9/ChatCli/internal/history"
)

// Slot 1 keeps the original database and shard paths. Other slots are
// independent archive roots. No room names or membership data are indexed.
const MaxRoomSlot = 99

func roomDirectory(dir string, slot int) (string, error) {
	if slot < 1 || slot > MaxRoomSlot {
		return "", denied
	}
	if slot == 1 {
		return dir, nil
	}
	for _, part := range []string{"rooms", strconv.Itoa(slot)} {
		dir = filepath.Join(dir, part)
		st, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !st.IsDir() {
			return "", history.ErrLocked
		}
	}
	return dir, nil
}

func RoomExists(dir string, slot int) (bool, error) {
	root, err := roomDirectory(dir, slot)
	if err != nil {
		return false, err
	}
	st, err := os.Lstat(filepath.Join(root, "room.db"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return false, history.ErrLocked
	}
	return true, nil
}

func RoomSlots(dir string) ([]int, error) {
	var slots []int
	for i := 1; i <= MaxRoomSlot; i++ {
		exists, err := RoomExists(dir, i)
		if err != nil {
			return nil, err
		}
		if exists {
			slots = append(slots, i)
		}
	}
	return slots, nil
}

func OpenRoomSlot(dir string, slot int, pass []byte, create bool, color int) (*Room, error) {
	root, err := roomDirectory(dir, slot)
	if err != nil {
		return nil, err
	}
	return OpenRoom(root, pass, create, color)
}
