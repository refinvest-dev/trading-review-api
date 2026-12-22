# CreateAccount 격리 구현·검증 기록

검증일: 2026-11-16. 기준 main `4118cef1d3eeae82b41ab9177228d9d9e635f549`(Go #80 병합).
**첫 Account 생성 Application·PostgreSQL 저장 경로의 격리 구현**이다.
[착수 범위](../docs/design/account-create-implementation.md)의 기존 동작·차이·수용 기준을 사용했다.
제품 wire/정책 정본은 Context이며 ADR-074/075 전체 채택·HTTP 연결·기존 DB 인계를 뜻하지 않는다.

아래 source 상대 링크는 구조 정리 후의 현재 경로다. 최초 구현 검증은 위 기준 commit, 후속 구조 회귀는 마지막 절로 구분한다.

이 기록 이후 [회원 권한 잠금](ACCOUNT_CREATION_AUTHORITY_VERIFICATION.md)을 생성·재호출 트랜잭션에 연결했고 [실제 커밋 응답 유실과 같은 키 복구](ACCOUNT_CREATION_UNKNOWN_RECOVERY_VERIFICATION.md)를 검증했다. 아래 코드는 첫 구현 당시의 실행 경계를 설명한다.

## 구현 경로

| 위치 | 실제 책임 |
|---|---|
| [Command/Result](../internal/modules/tradingrecord/contract/accountcreate/create.go) | in-process 입력·현재 metadata 결과·내부 오류. HTTP DTO/인증 증명·공개 오류 registry 아님 |
| [Application](../internal/modules/tradingrecord/account/internal/application/create.go) | Execute(ctx, Command) (Result, error), 입력·현재 owner 확인 능력 호출·replay/생성·commit 이후 Result |
| [fingerprint](../internal/modules/tradingrecord/account/internal/application/fingerprint.go) | 기존 operation namespace와 UTF-8 길이/NUL/SHA-256 표현·원문 보존 |
| [Store/Tx port](../internal/modules/tradingrecord/account/internal/port/account_creation.go) | Lookup/Claim·변경용 LoadByID·Insert·Complete와 작은 Tx 함수. 일반 Save/Update/Repository 강제 없음 |
| [PostgreSQL adapter](../internal/modules/tradingrecord/account/internal/adapter/postgres/store.go) | 기존 TR relation 이름·동일 Scope의 SQL, READ COMMITTED·수명/pool 검증, nullable mapping·복원 오류 처리 |
| [module 조립](https://github.com/refinvest-dev/trading-review-api/blob/e0edf30a0342d70f231faae1e1660023312b2292/internal/modules/tradingrecord/account_wiring.go) | Runner binding·도메인 ID 변환·필수 함수 주입·commit UNKNOWN의 내부 분류. 함수 값만 제공하며 bootstrap/HTTP에는 연결하지 않음 |

기존 Account New/Restore/private validate·Snowflake·Runner를 재사용했다. 공통 부모·새 Workflow 상태·
일반 Use Case interface·Context Tx lookup·새 dependency·production migration은 추가하지 않았다.
새 adapter는 역할 Port와 구체 기술 Adapter의 기존 기준에 따라 `outbound/postgres/accountcreate`에 뒀다.
기존 ownerquery adapter의 이동은 하지 않았다.

## 실행 순서와 source 차이

1. key/owner/venue/name을 검사한다. owner는 canonical positive decimal int64이며 float64를 경유하지 않는다.
   **필수 AuthorizeOwner 함수**를 매 요청 호출한다. 기본 허용값은 없으며 DB Tx 밖에서 실행한다.
2. 첫 짧은 Tx에서 기존 mapping을 `FOR UPDATE`로 확인한다. 있으면 owner-filtered Account를 잠그고
   후속 statement에서 tombstone을 확인한 뒤 현재 metadata를 반환한다. 정상 committed replay에서는 ID/clock을 호출하지 않는다.
3. mapping miss면 그 Tx를 변경 없이 마친다. 외부 durable Snowflake 능력으로 후보 ID를 발급하고 Domain New를 호출한다.
4. 두 번째 Tx에서 unique claim을 다시 수행한다. 경쟁자가 먼저 commit했으면 그 mapping을 새 statement로 읽고
   현재 Guard를 확인한다. 신규 승자는 Account Insert와 resource mapping Complete를 같은 Tx에서 끝낸다.
5. commit 성공 뒤에만 Result를 반환한다. 실패한 후보/Scope를 재사용하거나 자동으로 새 key를 만들지 않는다.

처음 조회의 miss는 신규 접수의 권위가 아니다. 실제 원자성은 최종 claim/Insert/Complete의 동일 Tx와 unique 제약이 보장한다.
race에서 발급됐지만 쓰지 않은 후보 ID는 버리며 재사용하지 않는다. ID 발급을 business callback에 넣지 않았다.

Core와 비교해 다음을 명시적으로 구분했다.

- NULL/0/음수·다른 owner/없는 resource로 향하는 committed mapping은 정상 replay 또는 새 생성으로 처리하지 않는다.
  공개 HTTP 오류는 미채택이며 내부 ErrIntegrity로 분류한다.
- replay는 현재 Account/Guard를 확인한 뒤 fingerprint를 비교한다. 삭제된 결과의 변경 payload도 ErrDeleted다.
  Core의 기존 claim-first conflict 순서를 그대로 옮긴 것은 아니며, 이 내부 우선순위를 새 HTTP registry 채택으로 해석하지 않는다.
- Insert는 `RETURNING`의 저장 snapshot을 Restore하고 Result에 사용한다. fixture의 최초/replay/DB createdAt 일치를 검증했다.
  Application에서 과거 시각·source/hash 시각을 반올림하지 않는다. T05 전체 precision/wire 정책의 채택은 별도다.
- 이름은 기존 Go Domain의 rune 1~100·UTF-8·NUL 규칙을 사용한다. Core UTF-16/Unicode parse 차이는 남아 있다.
  이를 새 public 입력 허용 범위로 활성화하지 않았다.

## 실제 수행한 검증

환경: Windows, 기존 Go 1.27.3 toolchain·CGO_ENABLED=0, `TRADING_REVIEW_REQUIRE_DB=1`.
기존 test support가 실제 database=`refinvest_integration`·loopback/fallback을 검사하고 고유 schema를 만들었다.
Core V1 모양의 Account/mapping fixture와 기존 기술 Snowflake fixture만 사용했으며 사용자 DB/migration은 변경하지 않았다.
fixture Member와 AuthorizeOwner 성공 함수는 **명시적인 테스트 대역**이며 실제 Core 권위 검증이 아니다.

| 검사 | 실제 결과 |
|---|---|
| `go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/...` | 기존 테스트 포함 pass event 110개, 실패 0·skip 0. 신규 16개 root group·43개 subcase(pass event 59개) |
| 신규 Go 파일 `gofmt -l` | 출력 없음 |
| `go mod tidy -diff -modfile=<LF local copy>` | 차이 없음. 기존 Windows go.mod/go.sum·CRLF 원본 보존 |
| `go build ./cmd/...` / `go vet ./...` | 통과 |
| `go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/database ./internal/platform/identity` | 실제 PostgreSQL 필수 상태로 통과 |

테스트 수는 root/subcase의 실행 이벤트 수이며 독립된 수용 시나리오 110개를 의미하지 않는다.
local race detector는 실행하지 않았다. GitHub CI는 exact PR head의 Linux/PostgreSQL/race 결과를 별도로 확인한다.

### 업무·정합성 테스트

- [Application](../internal/modules/tradingrecord/account/internal/application/create_test.go): Core 고정 fingerprint,
  원문/길이 구분, key 경계, 입력/권위 거절, 현재 ACTIVE/ARCHIVED replay, 삭제 우선, race loser,
  실패/UNKNOWN일 때 성공 Result 억제. synthetic Tx UNKNOWN은 실제 commit 응답 유실 실험이 아니다.
- [module/fixture](../internal/modules/tradingrecord/tests/integration/accountcreate/fixture_test.go): 실제 module → Application → Store →
  Runner와 durable Snowflake 연결, bigint decimal ID, 정상 replay의 무발급·현재 권위 재호출, 저장 시각 일치, Book 미생성.
- [저장/실패](../internal/modules/tradingrecord/tests/integration/accountcreate/storage_test.go): claim/Insert/Complete 전후 4개 지점 ×
  오류/취소/panic 3종에서 전체 rollback과 원 key 재접수; complete 0건; deferred FK commit 실패·unique/FK SQLSTATE;
  corrupt/foreign mapping, purged tombstone, namespace 격리, Tx missing/closed/foreign/nested와 잘못된 저장 상태.
- [경합](../internal/modules/tradingrecord/tests/integration/accountcreate/concurrency_test.go): 동일 key·동일/다른 입력과 삭제 선행/replay.
  서로 다른 connection의 backend PID 및 `pg_blocking_pids`로 실제 대기를 확인한 후 gate를 해제했다.
  sleep이나 timeout만으로 경합 성공을 주장하지 않았으며 생성한 goroutine을 join한다.

## 남은 조건

| 범위 | 이번에 증명하지 않은 것 |
|---|---|
| 실제 권위/HTTP | Core/Gateway 서비스 인증·위임·operation scope·현재 Member 권위와 commit 선형화·CSRF·실제 route/DTO/error/trace·공개 410 보완 |
| 전체 writer | 실제 삭제 요청/carrier·Member 변경/late create·다른 writer/FK/trigger까지 포함한 전체 잠금 graph. 이번 삭제 fixture 경합은 일부 row-lock 순서만 검증 |
| UNKNOWN | 실제 commit 응답 유실·늦은 commit·원 key fence를 사용한 제한된 복구 budget/진행 관측. 정상 같은 key replay 성공으로 모든 불명 장애 복구를 증명하지 않음 |
| 값/기존 데이터 | Unicode wire parse·이름 경계 합의, metadata field별 pin·wire 정밀도, legacy/corrupt mapping의 실제 복구 |
| 운영 DB/ID | 대상 catalog/history/권한·baseline/upgrade/backup restore·allocator node registry/seed/누락 state·다른 Core ID publisher 조율·단일 writer 인계 |
| 성능/외부 시스템 | 두 단계 Tx/preflight·row lock 비용의 EXPLAIN/부하, 실제 HTTP/E2E·Compute/Storage/ACK. CreateAccount는 장기 작업을 접수하지 않음 |

이 경로의 staging schema를 production 설치 DDL로 사용하거나 테스트 권위 대역을 runtime에 주입하지 않는다.
API/Worker bootstrap은 이번 변경으로 업무 route/job을 활성화하지 않는다. 다음 기능/연결 범위는
[준비도](DESIGN_READINESS.md)와 실제 consumer/정책 조건을 보고 별도로 정한다.

## 구조 리팩터링 회귀 검증

2026-11-16, 기준 main `da88ff925058ff92c8e9eb04c31940ebbf7ebda4`(Go #81 병합).
이 절은 위 최초 구현 이후의 **내부 표현·package/테스트 배치 정리** 결과다. 제품 정책·SQL/Tx 의미·
public/internal HTTP·운영 인계 범위는 확대하지 않았다.

| 대상 | 실제 변경 |
|---|---|
| Account/Book | 자체 private field 선언, Snapshot/Restore 명시 매핑. 기존 Snapshot/NewParams 모양·New/Restore/업무 메서드 API 유지 |
| Snapshot | 필요한 복원/저장 경계 값으로 유지. 모든 Aggregate의 필수 타입·내부 상태 재사용 규칙으로 삼지 않음 |
| 조립 | 모듈 root의 `account_wiring.go`. module.go는 공개 조립 진입점 관례이며 계층별 Module 객체/빌드 설정이 아님 |
| Application | `internal/application/account/create.go`, 관련 fingerprint와 unit test는 같은 package |
| PostgreSQL | `internal/adapter/outbound/postgres/account`와 `postgres/ownerquery`. Port의 persistence 역할 이름 유지. 이후 [ADR-0008](../docs/adr/0008-feature-packages-within-a-module.md)로 `account`·`ownerread` package에 이동 |
| 테스트 | Domain/Application unit은 대상 옆, 교차 계층 fixture·저장/경합 검증은 `tests/integration/accountcreate` |
| 규약 | depth/파일 수 검토 기준·naming·테스트 배치·직접 필드/Snapshot·조립과 접근/계층 통제 구분을 현행 문서에 반영 |

기존 생성/replay·fingerprint·Guard 우선·RETURNING metadata·Tx 수명·Snowflake 호출 순서와 오류 분류를 유지했다.
Book.New의 기존 parent 시각 검사도 이번 구조 변경에서 수정하지 않았다. 별도 제품/값 정책 후보를 함께 채택하지 않는다.
Book의 optional UUID 참조는 Restore/Snapshot 양방향 복사를 유지하며 실패한 Rename은 원본을 보존한다.

| 실제 검사 | 결과 |
|---|---|
| `go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/...` | pass event 110개·실패 0·skip 0. package 이동을 반영해 최초 구현의 테스트 목록과 비교했고 같은 110개 실행 항목이 확인됨 |
| source 비교 | 이동한 9개 파일은 package/alias/import/경로 변경 외 로직 동일. Snapshot/NewParams 필드 모양과 공개 contract·Store port·Runner·allocator 원문 보존 확인 |
| format / module | 변경 Go 파일 gofmt 통과. 기존 go.mod/go.sum 원본을 보존한 LF copy의 `go mod tidy -diff -modfile=...` 통과 |
| `go build ./cmd/...` / `go vet ./...` | 통과 |
| `go test -count=1 -timeout=90s ./internal/architecture ./internal/platform/database ./internal/bootstrap` | 필수 PostgreSQL 상태로 통과. production 금지 import·중첩 internal·Runner·bootstrap 회귀 포함 |

검증은 Windows의 기존 Go 1.27.3/격리 loopback integration DB 환경에서 수행했다. 110은 root/subtest 실행
이벤트 수이며 신규 업무 시나리오 수가 아니다. 통합 테스트를 모듈 내부의 별도 디렉토리로 옮겨도
중첩 internal의 허용 트리와 `go test ./...` 탐색을 유지한다. 테스트 접근을 위해 runtime API를 공개하지 않았다.
현재 코드 상대 링크는 새 경로로 연결하고 고정 commit permalink·과거 실행 결과는 당시 증거로 보존했다.

local race·실제 HTTP/정상 인증·실제 commit 응답 유실·전체 writer graph·운영 DB/ID 인계는 이번 검증으로
완료하지 않았다. GitHub Linux/PostgreSQL/race CI는 exact PR head 결과를 별도로 확인한다.
