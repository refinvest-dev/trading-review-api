# Domain 예제: 생성·복원·검증·변경·이벤트

[작성 규칙](../21-coding-conventions.md)의 구체 예제다. 아래 Book은 이름/식별자/생성 시각/저장 version과
메모리 이벤트만 다루는 **부분 모델**이다. 실제 Book의 product/mode/settlement/timezone·owner/Guard·
삭제/lifecycle/latest pointers를 생략했다. 이 코드만으로 TradingBook Aggregate나 Rename API를 구현한
것으로 보지 않는다. 실제 Scope 모델은 [현재 코드](../../../internal/modules/tradingrecord/ownerread/internal/domain/book_scope.go)를 따른다.

displayName의 1..100 길이는 현재 Core OpenAPI 요청 schema와 맞춘 예이며, 이름을 trim/보정하지 않는다.
아래 AccountID/Version은 설명용 타입/필드다. production은 ident.AccountID와 실제 persistence version
계약을 대조한다. NameChanged도 이벤트 버퍼 설명용이며 채택된 외부 event schema가 아니다.

## book.go (독립 컴파일 가능한 부분 모델)

```go
package book

import (
	"errors"
	"time"
	"unicode/utf8"
)

var (
	ErrInvalidName  = errors.New("invalid book name")
	ErrInvalidState = errors.New("invalid book state")
)

type ID int64
type AccountID int64

type Name struct{ value string }

func NewName(raw string) (Name, error) {
	if !utf8.ValidString(raw) || utf8.RuneCountInString(raw) < 1 ||
		utf8.RuneCountInString(raw) > 100 {
		return Name{}, ErrInvalidName
	}
	return Name{value: raw}, nil
}

func (n Name) String() string { return n.value }

// Snapshot is a domain value, not a SQL row or JSON response.
type Snapshot struct {
	ID        ID
	AccountID AccountID
	Name      string
	CreatedAt time.Time
	Version   int64
}

// Values only: this example has no mutable nested payload.
type NameChanged struct {
	BookID ID
	Name   string
}

type Book struct {
	id        ID
	accountID AccountID
	name      Name
	createdAt time.Time
	version   int64
	pending   []NameChanged
}

func New(id ID, parent AccountID, name string, createdAt time.Time) (*Book, error) {
	value, err := NewName(name)
	if err != nil {
		return nil, err
	}
	b := &Book{id: id, accountID: parent, name: value, createdAt: createdAt}
	if err := b.validate(); err != nil {
		return nil, err
	}
	// Add a creation event here only when a real consumer requires it.
	return b, nil
}

func Restore(s Snapshot) (*Book, error) {
	value, err := NewName(s.Name)
	if err != nil {
		return nil, err
	}
	b := &Book{id: s.ID, accountID: s.AccountID, name: value,
		createdAt: s.CreatedAt, version: s.Version}
	if err := b.validate(); err != nil {
		return nil, err
	}
	// Preserve stored identity/time/version; pending events are intentionally empty.
	return b, nil
}

func (b *Book) validate() error {
	if b == nil || b.id <= 0 || b.accountID <= 0 || b.createdAt.IsZero() || b.version < 0 {
		return ErrInvalidState
	}
	if _, err := NewName(b.name.value); err != nil {
		return ErrInvalidState
	}
	return nil
}

// Getters require a constructed, non-nil receiver. Their values are not authorization.
func (b *Book) ID() ID       { return b.id }
func (b *Book) Name() string { return b.name.String() }

func (b *Book) Rename(raw string) error {
	if err := b.validate(); err != nil {
		return err
	}
	value, err := NewName(raw)
	if err != nil {
		return err
	}
	if b.name == value {
		return nil
	}
	candidate := *b
	candidate.name = value
	// Only scalar/value fields change. Do not mutate candidate.pending here:
	// a struct copy would still share the old slice backing array.
	if err := candidate.validate(); err != nil {
		return err
	}
	b.name = value
	b.pending = append(b.pending, NameChanged{BookID: b.id, Name: value.String()})
	return nil
}

func (b *Book) Snapshot() (Snapshot, error) {
	if err := b.validate(); err != nil {
		return Snapshot{}, err
	}
	return Snapshot{ID: b.id, AccountID: b.accountID, Name: b.name.String(),
		CreatedAt: b.createdAt, Version: b.version}, nil
}

func (b *Book) PendingEvents() []NameChanged {
	if b == nil {
		return nil
	}
	return append([]NameChanged(nil), b.pending...)
}

// Use only after a known commit, or discard this entire instance.
func (b *Book) ClearEvents() {
	if b != nil {
		b.pending = nil
	}
}
```

New와 Restore는 의도가 달라 별도 함수다. 검증 로직은 private validate/VO로 공유한다. Restore에서 New를
호출해 생성 시각/version/default/event를 다시 만들지 않는다. 새 객체의 고정 초기값과 저장된 상태 복원을
한 함수의 boolean 플래그로 신규/복원 모드를 전환하는 방식은 기본으로 채택하지 않는다.

Snapshot의 공개 field는 adapter가 조립할 수 있지만 Restore가 다시 검증한다. DB mapper가 무검증
constructor나 unsafe로 private field를 채우는 경로를 만들지 않는다. Snapshot에 참조 필드가 생기면 양방향
복사 규칙을 추가한다. Insert/Update는 Snapshot/ValidateForSave 경계를 거쳐야 한다. 일반 getter는 저장 검증이 아니다.
Reader의 projection과 Store의 Aggregate 복원/Insert/Update 구분은 [23번](../23-reader-store-contracts.md)을 따른다.

예제는 version을 임의 증가시키는 SetVersion을 공개하지 않는다. 실제 CAS 저장은 expected persisted version을
조건으로 갱신하고, 성공한 새 version을 어떻게 반환/반영할지 실제 Store 계약에서 정한다. Tx 실패 후 같은
Aggregate의 version만 되돌려 재사용하는 방법은 쓰지 않는다. 대량 append-only 모델에 generic CAS를 강제하지 않는다.

## 최소 회귀 시나리오

| 입력/행위 | 기대 |
|---|---|
| 빈 이름/101 code point/잘못된 UTF-8로 New/Restore | 객체 없이 error |
| zero ID/parent/time 또는 음수 version 복원 | error, 기본값 보정 없음 |
| zero/nil Book의 Rename/Snapshot | error, panic으로 업무 오류 처리하지 않음 |
| 유효 Rename 후 잘못된 Rename | 이름·기존 pending event 불변 |
| 같은 이름 Rename | 추가 이벤트 없음 |
| PendingEvents 반환 slice 수정 | Aggregate의 이벤트 불변 |
| Snapshot을 수정 | 원 Aggregate 불변, Restore 시 다시 검증 |
| 저장 Snapshot에서 Restore | 같은 값/version/time, pending event 없음 |

DB Guard·CAS·Outbox commit과 owner 차단은 이 순수 모델 테스트가 증명하지 않는다. event 버퍼를 실제로
도입할 때는 [21번의 commit 규칙](../21-coding-conventions.md#domain-event와-영속-발행)을 함께 적용한다.

독립 검증 방법: 위 fenced block을 임시 module의 book.go에 복사하고 `go mod init example.invalid/bookrecipe`,
`gofmt -w book.go`, `go vet ./...`, 위 시나리오의 `_test.go`를 작성해 `go test ./...`를 실행한다.
production domain에 예제 Book을 추가하지 않는다.

오류의 공개 분류는 [24번](../24-error-contracts.md)을 따른다. 같은 이름 오류라도 요청 입력과 저장된
상태의 Restore 실패를 구분한다. 위 코드는 Domain 부분 모델이며 client version/DB CAS·no-op 권한
검사·wire 오류 매핑을 구현하지 않았다. 해당 규칙은 [23번](../23-reader-store-contracts.md)과 실제 Use Case에 적용한다.
