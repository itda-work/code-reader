// Package trust remembers which opened folders the user trusts, and is the one
// place the trust policy lives (#16 is not decided yet, so everything that
// would change with it is here).
//
// Policy today (the #16 recommendation): ask once per folder, remember the
// answer by the folder's real path, let the user take it back. Until a folder
// is trusted no language server or cargo is started for it and no git object is read;
// the language server package checks Trusted immediately before starting a
// process.
//
// Trusting a folder means two things. Its build scripts, proc macros and the
// tools it names may run on this machine when a language server analyses it or
// cargo check looks for its errors.
// And its git history is read, the earlier contents of its files included
// (internal/gitlist checks Trusted immediately before starting git for it),
// wherever the repository says its objects are, also outside the folder;
// reading history does not run the filters, diff or signature programs the
// repository names. The app and the language servers still do not write to the
// folder (but for one time stamp, see internal/gitlist) and do not reach the
// network (see internal/lsp and internal/gitlist for how).
package trust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// FileName is the trust file inside the data folder.
const FileName = "trust.json"

// Policy names the policy in force, for the screen and the report.
const Policy = "ask-once-per-folder"

// Consequences lists, in the words shown on the trust band, what may run and
// what is read once a folder is trusted. Kept here so the policy and its
// description change together.
func Consequences() []string {
	return []string{
		"Rust: 빌드 스크립트(build.rs)와 proc macro가 이 기기에서 컴파일되어 실행됩니다.",
		"Rust: 연 폴더 밖이라도 cargo가 닿는 곳의 빌드 스크립트와 proc macro도 실행됩니다. 경로 의존성(path = \"../다른-크레이트\")과, 연 폴더를 품은 상위 워크스페이스의 다른 구성원이 그렇습니다.",
		"Rust: 저장소의 .cargo/config.toml이 cargo에 주는 설정(환경 변수, 링커 등)이 적용될 수 있습니다. 컴파일러와 컴파일러 래퍼는 앱이 정한 것으로 덮어씁니다.",
		"Rust: 오류를 찾으려고 앱이 cargo check를 돌립니다. 위의 빌드 스크립트, proc macro, 링커가 이때도 실행됩니다. 오류 검사는 설정에서 끌 수 있습니다.",
		"Python: 언어 서버가 저장소의 설정 파일(pyproject.toml, ty.toml)을 읽습니다.",
		"Go: 언어 서버가 go 명령을 돌립니다. cgo를 쓰는 저장소에서는 저장소의 C 코드를 C 컴파일러로 컴파일하고 pkg-config를 부릅니다. 저장소의 프로그램과 go:generate는 실행하지 않습니다.",
		"Go: 연 폴더 위쪽의 go.mod와 go.work를 따라 폴더 밖의 모듈도 읽습니다.",
		"TypeScript·JavaScript, Svelte: 언어 서버가 저장소의 설정 파일(tsconfig.json, package.json)과, 그것이 가리키는 폴더 밖의 파일을 읽습니다. 저장소에 든 TypeScript, 플러그인, svelte.config.js는 실행하지 않고, 타입 정의를 내려받지 않습니다.",
		"정의, 구현, 사용처, 호출, 타입의 답이 가리킨 라이브러리 원문을 폴더 밖에서 읽어 보입니다. 앱이 스스로 찾은 라이브러리 폴더 안의 원문 파일만 읽고, 그 밖의 파일은 어디인지만 보입니다. 설명 상자의 글은 언어 서버가 만들어서, 저장소가 가리킨 폴더 밖 파일의 주석이나 상수 값이 들 수 있습니다.",
		"git: 이력(작성자, 커밋)과 커밋된 파일의 옛 내용을 읽어 화면에 보입니다. 저장소가 다른 git 폴더를 가리키면 연 폴더 밖의 이력도 읽습니다. 저장소가 지정한 필터나 diff 프로그램은 실행하지 않습니다.",
		"읽음으로 표시한 파일의 글을 이 기기의 앱 데이터에 사본으로 남겨, 읽은 뒤 바뀐 줄을 보입니다. 이름이 비밀 파일인 것은 남기지 않습니다. 변경함의 기준 메뉴에서 지울 수 있습니다.",
		"앱과 언어 서버는 저장소에 쓰지 않고 네트워크로 나가지 않습니다. 다만 인덱스를 나눠 둔 저장소(split index)에서는 git이 .git 안 공유 인덱스 파일의 고친 시각을 바꿉니다. 빌드 산출물은 앱 캐시 폴더에 둡니다. 실행된 저장소 코드가 스스로 하는 일까지 막지는 못합니다.",
	}
}

type record struct {
	GrantedAt time.Time `json:"grantedAt"`
}

type file struct {
	Version int               `json:"version"`
	Folders map[string]record `json:"folders"`
}

// Store reads and writes the trust file.
type Store struct {
	path string
	mu   sync.Mutex
}

// NewStore keeps the trust file in dir.
func NewStore(dir string) *Store { return &Store{path: filepath.Join(dir, FileName)} }

// key is the real path of a folder: absolute, symbolic links resolved.
func key(folder string) (string, error) {
	abs, err := filepath.Abs(folder)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func (s *Store) load() (file, error) {
	f := file{Version: 1, Folders: map[string]record{}}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		// A broken file trusts nothing; it is replaced on the next change.
		return file{Version: 1, Folders: map[string]record{}}, fmt.Errorf("trust: %s does not parse: %w", FileName, err)
	}
	if f.Folders == nil {
		f.Folders = map[string]record{}
	}
	return f, nil
}

func (s *Store) save(f file) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), FileName+".*.tmp")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// Trusted reports whether folder (by its real path) is trusted. Any error
// reading the file means "not trusted".
func (s *Store) Trusted(folder string) bool {
	k, err := key(folder)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return false
	}
	_, ok := f.Folders[k]
	return ok
}

// Set trusts folder (on) or takes the trust back (off).
func (s *Store) Set(folder string, on bool) error {
	k, err := key(folder)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, _ := s.load()
	if on {
		f.Folders[k] = record{GrantedAt: time.Now().UTC()}
	} else {
		delete(f.Folders, k)
	}
	return s.save(f)
}
