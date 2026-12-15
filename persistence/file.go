package persistence

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"viveSyncBroker/lib"

	"google.golang.org/protobuf/proto"
)

const StudyPrefix = "study"

// FileHandler represents a handler to persist Command to a CSV file.
type FileHandler struct {
	paused         *sync.Mutex
	prefix         string
	participantNum int
	passNum        int
	fileHandle     *os.File
	writeChan      chan proto.Message

	sendMu sync.Mutex
	closed bool
	done   chan struct{}
}

// NewFileHandler creates a new PersistenceHandler and creates persistence files
func NewFileHandler() *FileHandler {
	ph := &FileHandler{
		paused: &sync.Mutex{},
	}
	return ph
}

func (ph *FileHandler) Init() error {
	if ph.fileHandle == nil {
		if err := ph.openFile(); err != nil {
			return err
		}
	}
	ph.sendMu.Lock()
	defer ph.sendMu.Unlock()
	if ph.writeChan == nil {
		ph.writeChan = make(chan proto.Message)
		ph.done = make(chan struct{})
		go ph.persistRoutine()
	}
	return nil
}

func (ph *FileHandler) Close() error {
	ph.sendMu.Lock()
	if !ph.closed {
		ph.closed = true
		if ph.writeChan != nil {
			close(ph.writeChan)
		}
	}
	done := ph.done
	ph.sendMu.Unlock()
	if done != nil {
		<-done
	}
	return ph.closeFile()
}

// SetPrefix sets the study prefix and restarts the file persistor
func (ph *FileHandler) SetPrefix(prefix string) error {
	ph.prefix = prefix
	if !ph.initialized() {
		return nil
	}
	return ph.restart()
}

func (ph *FileHandler) initialized() bool {
	ph.sendMu.Lock()
	defer ph.sendMu.Unlock()
	return ph.writeChan != nil && !ph.closed
}

// AddParticipantData adds data for a participant
func (ph *FileHandler) AddParticipantData(data any) error {
	return errors.New("not implemented")
}

func (ph *FileHandler) SaveQuestionnaire(subscale string, data []byte) error {
	return errors.New("not implemented")
}

// SetParticipant sets the participant number and restarts the file persistor
func (ph *FileHandler) SetParticipant(participant int) error {
	ph.participantNum = participant
	if !ph.initialized() {
		return nil
	}
	return ph.restart()
}

func (ph *FileHandler) LastParticipant() (int, error) {
	participantSet := lib.NewSet[int]()
	files, err := filepath.Glob(filepath.Join(persistFolder(), "*.txt"))
	if err != nil {
		return 0, err
	}
	for _, f := range files {
		partName := strings.Split(strings.TrimSuffix(filepath.Base(f), ".txt"), "_")[0]
		part, err := strconv.Atoi(partName)
		if err != nil {
			return 0, err
		}
		participantSet.Add(part)
	}
	lastParticipant := participantSet.Highest()
	if lastParticipant == nil {
		return 0, nil
	}
	return *lastParticipant, nil
}

// AddTrialData adds data for a trial
func (ph *FileHandler) AddTrialData(data any) error {
	return errors.New("not implemented")
}

// SetTrial sets the pass number and restarts the file persistor
func (ph *FileHandler) SetTrial(pass int) error {
	ph.passNum = pass
	if !ph.initialized() {
		return nil
	}
	return ph.restart()
}

func (ph *FileHandler) LastTrial() (int, error) {
	trialSet := lib.NewSet[int]()
	files, err := filepath.Glob(filepath.Join(persistFolder(), fmt.Sprintf("%d_*.txt", ph.participantNum)))
	if err != nil {
		return 0, err
	}
	for _, f := range files {
		parts := strings.Split(strings.TrimSuffix(filepath.Base(f), ".txt"), "_")
		if len(parts) < 2 {
			return 0, fmt.Errorf("invalid trial filename: %s", f)
		}
		part, err := strconv.Atoi(parts[1])
		if err != nil {
			continue
		}
		trialSet.Add(part)
	}
	lastTrial := trialSet.Highest()
	if lastTrial == nil {
		return 0, nil
	}
	return *lastTrial, nil
}

// persistFolder returns the configured persistence folder, defaulting to the
// working directory.
func persistFolder() string {
	folder := os.Getenv("PERSIST_FOLDER")
	if folder == "" {
		return "."
	}
	return folder
}

// restart closes the old storage file and open a new one
func (ph *FileHandler) restart() error {
	ph.paused.Lock()
	defer ph.paused.Unlock()
	// Close old file
	if err := ph.closeFileLocked(); err != nil {
		return err
	}
	// Open new file
	return ph.openFileLocked()
}

// createFilename assembles a filename for the logs.
func (ph *FileHandler) createFilename() string {
	pattern := []string{ph.prefix}
	if ph.participantNum > 0 {
		pattern = append(pattern, strconv.Itoa(ph.participantNum))
		// Passes can only be set if a participant is set
		if ph.passNum > 0 {
			pattern = append(pattern, strconv.Itoa(ph.passNum))
		} else {
			pattern = append(pattern, "pre")
		}
	}
	pattern = append(pattern, time.Now().Format("20060102-150405"))

	return filepath.Join(persistFolder(), strings.Join(pattern, "_")+".txt")
}

// openFile creates a new file for the persistor.
func (ph *FileHandler) openFile() error {
	ph.paused.Lock()
	defer ph.paused.Unlock()
	return ph.openFileLocked()
}

func (ph *FileHandler) openFileLocked() error {
	f, err := os.OpenFile(ph.createFilename(), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	ph.fileHandle = f
	return nil
}

// closeFile closes the writer to the persistence file.
func (ph *FileHandler) closeFile() error {
	ph.paused.Lock()
	defer ph.paused.Unlock()
	return ph.closeFileLocked()
}

func (ph *FileHandler) closeFileLocked() error {
	if ph.fileHandle == nil {
		return nil
	}
	err := ph.fileHandle.Close()
	ph.fileHandle = nil
	return err
}

// persistRoutine reads from the persistence channel and writes to the file
func (ph *FileHandler) persistRoutine() {
	if ph.done != nil {
		defer close(ph.done)
	}
	for msg := range ph.writeChan {
		buf, err := json.Marshal(msg)
		if err != nil {
			log.Println(err)
			continue
		}
		ph.paused.Lock()
		if ph.fileHandle != nil {
			_, err = ph.fileHandle.Write(buf)
		}
		ph.paused.Unlock()
		if err != nil {
			fmt.Println(err)
		}
	}
}

// AddEntry adds a message with an identifier to the persistence channel.
func (ph *FileHandler) AddEntry(id string, msg proto.Message) error {
	ph.sendMu.Lock()
	defer ph.sendMu.Unlock()
	if ph.closed || ph.writeChan == nil {
		return errors.New("file persistence is closed")
	}
	ph.writeChan <- msg
	return nil
}
