# Book metadata/GetBook·ListBooks 격리 구현 검증

검증일: 2026-11-17. Go 기준 `b87b1b47806352c00b0afa4ddbf44a84f9a8fabb`(작성 규약 Go #89 병합).
Context [ADR-083 정본](https://github.com/refinvest-dev/context/blob/7d8b91d91b0a53c7a92fa46b1b2f6e5c7af97cd5/docs/TRADING_REVIEW_BOOK_METADATA_POLICY.md)의
metadata 한정 범위를 구현했다. [착수 범위](../docs/design/book-list-implementation.md)·[정책 연결 기록](BOOK_METADATA_POLICY_REVIEW.md)을 따른다.
업무 HTTP·실제 Member 권위·Core relay/consumer·migration/운영 인계는 연결하지 않았다.

## 코드와 책임

| 위치 | 실제 변경 |
|---|---|
| [Book read Guard](../internal/modules/tradingrecord/internal/domain/book/access.go) | ACTIVE/ARCHIVED metadata 허용. owner·parent 관계/venue·MVP·lifecycle/generation·삭제 검증 유지 |
| [Query/Result](../internal/modules/tradingrecord/contract/ownerquery/list_books.go) | 작은 ListBooksQuery/BookPage와 기존 Book value projection. HTTP DTO·새 public 필드 없음 |
| [Application](../internal/modules/tradingrecord/internal/application/ownerquery/list_books.go) | canonical owner/parent·pagination/overflow, Tx 밖 필수 authority, parent Guard 우선, item/total 무결성, commit 뒤 Result |
| [목록 Port](../internal/modules/tradingrecord/internal/port/outbound/persistence/book_list.go) | parent Found/Deleted/Scope + bounded item/total snapshot, 작은 BookListReader/Tx. 모듈 공개 계약에 Domain/pgx 노출 없음 |
| [PostgreSQL Reader](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/ownerquery/list_books.go) | parent/삭제 proof·visible items/count를 단일 statement로 획득. nullable JSON row를 private int64/time 타입으로 decode, Scope.ReadRows 사용 |
| [module 조립](https://github.com/refinvest-dev/trading-review-api/blob/e0edf30a0342d70f231faae1e1660023312b2292/internal/modules/tradingrecord/book_list_wiring.go) | 같은 pool/Runner Scope와 필수 AuthorizeOwner, 작은 실행 함수. default allow/HTTP mount/새 giant Facade 없음 |

기존 GetBook Application/Reader는 변경하지 않고 새 정책을 적용한 read Guard를 소비한다. 두 단건 Queries/OwnerReader interface도 확장하지 않았다.
Domain Guard/그 테스트·bootstrap의 archive 기대값만 기존 Go 파일에서 변경했고, 다른 기존 Go 파일 116개는 보존했다.
생성 Store·CreateBook/replay·ID allocator·database Runner·Account 목록과 go.mod/go.sum을 변경하지 않았다.

Application 흐름은 입력 → authority callback(Tx 밖) → 짧은 Tx의 Reader → parent Guard → 페이지/항목 검증 → commit → Result다.
숫자 OwnerID는 인증 증명이 아니다. authority는 명시적 synthetic stub으로만 검증했으며 실제 issuer/Member 철회와 commit 선형화를 구현하지 않았다.

## 허용·차단·결과 의미

- ACTIVE/ARCHIVED parent×Book 네 조합에서 GetBook/ListBooks metadata가 동일하다. 저장된 ID·상태·이름·시각·pointer/version/generation은 변경하지 않는다.
- parent tombstone/삭제 상태는 count 0·빈/범위 밖 page라도 오류다. 물리 purge 뒤 보존된 owned proof도 정상 []로 바꾸지 않는다.
- child tombstone/삭제 상태는 단건 차단·목록/total 제외다. foreign owner/type의 tombstone은 own 대상에 잘못 적용하지 않는다.
- 동일 owner/parent·삭제되지 않은 가시 집합에서 items/count를 함께 계산한다. 정상 빈 page·범위 밖 page는 nonnil []와 실제 total이다.
- typed int64 JSON decode/decimal ID로 2^53 초과 값을 보존한다. map/float64·새 clock·Aggregate Restore를 사용하지 않는다.
- 항목의 owner/parent/venue·설정/MVP·lifecycle/generation·View 일치·시각/필수 값·개수·중복·정렬을 검증한다. 손상 item을 건너뛰며 성공으로 만들지 않는다.
- 현재 metadata 조회와 같은 legacy timezone 원문 범위를 유지한다. 새 생성 IANA catalog 검증을 조회에 소급 적용하지 않는다.
- 신규 CreateBook·생성 replay의 ACTIVE 요구는 그대로다. metadata가 허용돼도 archive parent/Book의 과거 생성 replay는 거절될 수 있다.
- grant·Artifact·Ledger/Analysis 결과 접근·Import/Compute/재처리·삭제/control·Archive API의 추가 권한은 없다.

새 public endpoint·오류 code/status·필드/nullable·namespace/hash/vector는 만들지 않았다. 반환 오류의 context/기술 원인 연결은 내부용이며 raw error를 HTTP로 직렬화하라는 뜻이 아니다.

## 수행한 수용과 회귀

[단위 테스트](../internal/modules/tradingrecord/internal/application/ownerquery/list_books_test.go),
[metadata 정책/생성 경계](../internal/modules/tradingrecord/tests/integration/booklist/metadata_test.go),
[Reader/SQL](../internal/modules/tradingrecord/tests/integration/booklist/reader_test.go),
[snapshot/취소](../internal/modules/tradingrecord/tests/integration/booklist/snapshot_test.go)를 실행했다.

| 범위 | 확인한 결과 |
|---|---|
| metadata matrix | 네 조합 Get/List 동일 projection, archived status/시각/이름 보존, 기존 opaque UUID pointer·version/generation 비변경 |
| 입력/authority | ID canonical·범위·page/size/overflow, authority 순서·매번 호출·실패·default allow 없음, nil/취소·부분 결과 억제 |
| parent 우선권 | own/foreign/absent·삭제 상태·tombstone·purged proof·손상, 빈/최대 offset에서도 Guard 오류 유지 |
| child/페이지 | 다른 owner/Account·삭제/tombstone 제외, foreign owner/type proof 분리, first/last/all/빈/범위 밖/최대 offset·정확 total |
| 손상/값 | generation·빈 timezone·infinity·관계/설정·중복/역정렬·시각/개수 모순 거절, bigint ID tie-break |
| parent snapshot | SELECT 내부 fixture gate에서 실제 blocker를 관측한 뒤 별도 연결이 parent tombstone·삭제 상태·purge/proof commit. 진행 중 응답은 이전 Guard/items/count, 이후 새 조회는 차단 |
| child snapshot | 같은 방식의 child insert·tombstone·삭제 상태·archive·child scan 중 parent 삭제. 이전 응답/다음 응답의 일관된 상태·archive 포함 보존 |
| 생성/replay 회귀 | 실제 생성 후 parent 또는 Book archive: metadata Get/List 허용, 원 key replay는 거절·ID 재발급 없음. archive parent 아래 신규 생성도 계속 거절 |
| Tx/실패 | missing/closed/foreign/nested Scope·READ COMMITTED 밖 거절, 실제 deferred FK commit 실패에 zero Result·fixture 쓰기 rollback |
| 자원/취소 | 실제 blocked SELECT의 cancel/deadline, 원 오류/cleanup observer 보존·최종 pool 반환·재조회, Rows.Err/Close 경로와 오류 시 부분 page 없음 |
| writer | parent/Book의 미commit row UPDATE lock을 가진 동안 목록 완료, 미commit 값 노출·row lock 대기 없음 |
| 기존 회귀 | Account/Book 생성·단건·Account 목록·Domain·bootstrap 및 architecture/database/ID 기반 검사 |

gate는 owned fixture schema의 view/function·advisory lock이며 runtime SQL에 hook/잠금을 넣지 않았다.
순서는 backend blocker와 commit으로 관측했고 sleep을 경합 증거로 사용하지 않았다. goroutine은 실패 cleanup에서도 join한다.
이 fixture를 실제 DeletionRequest·전체 writer graph·운영 삭제 수용으로 확대하지 않는다.

### 실제 명령·집계

- 변경 파일 gofmt 검사, go mod tidy -diff(LF 임시 modfile; 원 파일 보존).
- `go build ./cmd/...`, `go vet ./...`.
- `go test -json -p 1 -count=1 -timeout=3m ./internal/modules/tradingrecord/... ./internal/bootstrap`.
- `go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/database ./internal/platform/identity`.

최종 결과는 targeted **375 pass events / 실패 0 / skip 0**이며 신규 최상위 **16개 그룹·93개 하위 사례**다.
상위/하위 event 합계이며 375개 독립 시나리오라는 뜻은 아니다. 기존 Domain/Bootstrap의 기대값 변경·기존 회귀도 포함한다.
metadata 정책과 Reader/SQL 테스트는 같은 디렉터리에서 파일만 분리했고 기존 test 본문을 그대로 보존했다.

### 로컬 재실행 중 fixture 접속 실패

최초 병렬 실행은 통과했다. 테스트 파일을 분리한 뒤 재실행에서는 기존 `TestBookReplayScopeAndCorruptMapping/archived`가
fixture DB identity 확인 단계에서 한 번 실패했다. 업무 assertion 실패는 아니지만 이를 성공으로 기록하지 않았다.
실패 로그를 보존했고 현재 DB identity/연결 한도/세션을 읽기 전용 확인했다. 현재 상태만으로 과거 접속 실패의 원인은 확정하지 못했다.
후속 로컬 검증은 `-p 1`로 패키지를 직렬 실행해 통과했다. production/CI 병렬 설정이나 DB 설정은 변경하지 않았다.

DB는 loopback refinvest_integration의 owned 무작위 schema만 사용/정리했다. 기존 대상 DB 초기화·E2E는 수행하지 않았다.
Windows 로컬은 CGO=0이어서 race detector는 미실행이다. PR exact head의 실제 CI/race 결과는 별도로 확인한다.
문서 링크/anchor/고정 source·공백·허용 diff·사용자/환경 파일 보존을 검사하며 로컬 로그는 integration ignored `.integration-data/`에 둔다.

## 남은 검증/연결

실제 service/사용자 위임·Member authority·Core relay/Web consumer·HTTP/trace/DTO·pointer/nullable·E2E는 별도다.
현재 Core의 이전 GetBook/ListBooks 동작을 수정하거나 runtime/route를 활성화하지 않았다. ADR-074/075의 나머지는 DRAFT다.
큰 count/offset·실행 계획/DB 메모리·부하/SLO, 전체 writer/실제 삭제·backup/restore·DB history/ID/단일 writer 인계도 수행하지 않았다.
주입한 Tx 오류·deferred FK 실패를 실제 commit 응답 유실/UNKNOWN 복구 증거로 해석하지 않는다.
