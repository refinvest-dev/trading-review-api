# Book 삭제 접수의 Go 구현 경계

제품 정책은 [Context ADR-094](https://github.com/refinvest-dev/context/blob/faf0b2dd93c3bec46f6e939c6ef94e6f4354e7dc/docs/TRADING_REVIEW_DELETE_BOOK_POLICY.md)다.
고정 commit의 결정은 Book DELETE 하나에 적용한다. 여기서는 기존 Go 코드에 연결할 경로와 검증 순서를 정의한다.

## 요청 처리와 소유권

| 경계 | 구현할 책임 |
|---|---|
| Core 중계와 Go HTTP | Go 내부 DELETE는 기존 경로의 Book ID와 단일 `Idempotency-Key`를 검증하고 삭제 전용 권위 capability를 호출한다. Core 중계는 후속이다. |
| Workflow | 접수 Tx를 시작한다. 같은 Scope의 Record·Analysis 능력을 조율하고 commit 성공 뒤 결과를 반환한다. 같은 키로 복구할 때도 각 호출의 현재 Member 잠금을 확인한다. |
| TradingRecord | 검증된 Book/Account 관계, 상태와 삭제 차단, 기존 키·Request, 원 count/closure와 checklist를 판단·보존한다. |
| Analysis | 해당 Book의 영향을 받는 논리 Run·결과와 정리 작업을 자기 저장소에서 찾고 차단·정리 의도를 같은 Tx에 저장한다. |

새 요청에는 `TRADING_BOOK / BOOK_SUBTREE`를 고정한다. Account·Book은 각각 ACTIVE 또는 ARCHIVED일 수 있다.
[기존 PostgreSQL Scope Guard](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope/locks.go)로
owner를 제한하고 Account→Book을 잠근 뒤 현재 Tombstone과 관계를 다시 확인한다.
Import 및 CreateBook의 ACTIVE-only 판정을 삭제 접수로 재사용할 수 없다.

원 namespace를 잠근 뒤 정상 완료 매핑이 있으면 Record의 request 조회로 분기한다. Root 제거 뒤에도
보관 요청의 owner·target type·target ID·scope와 원 fingerprint가 일치하면 같은 ID를 현재 상태로 반환한다.
이 분기는 Book Root의 활성 상태·새 ID·Analysis 정리 intent를 요구하지 않는다. 새 키, 변경 대상,
손상 매핑의 오류 우선순위는 ADR-094의 판정을 따른다.

## 구현된 TradingRecord 참여 범위

[Book 삭제 계약](../../../internal/modules/tradingrecord/contract/bookdelete/resolve.go)을 기존
[모듈 조립](../../../internal/modules/tradingrecord/deletion/book.go)에서 실제 READ COMMITTED Tx에 결속했다.

- `Replay`는 owner와 `deleteTradingBook` namespace의 기존 매핑을 잠근다. 동일 Book의 저장된 요청과
  체크포인트를 한 문장에서 읽어 원 counts와 `LEGACY_PARTIAL`을 보존한다. 이미 제거된 Book/Account를 조인하지 않는다.
  불완전하거나 다른 request에 연결된 매핑은 정합성 오류, 다른 Book에 사용된 정상 키는 충돌이다.
- `LockTarget`은 owner로 제한해 Account→Book을 잠그고 현재 상태·세대·tombstone을 확인한다. ACTIVE와 ARCHIVED의
  네 조합을 허용한다. 같은 Tx에서 이후 저장 단계가 사용할 Account/Book ID와 현재 Book 세대를 반환한다.

## Workflow의 Member·멱등 키 잠금

[`PrepareBook`](../../../internal/workflow/application/deletion/book.go)은 외부 권위 체크에서 승인된 Member
revision을 받아, 같은 Tx에 결속된 TradingRecord의 Member → 키 → 기존 receipt 또는 Account→Book 순서를 실행한다.
[Core Auth SQL](https://github.com/refinvest-dev/core-api/blob/10951fdb0752df0bd775364ca79e2e9436e2cdda/auth/adapter/persistence/src/main/resources/sql/member-authority-book-delete-candidate.sql)을
호출해 현재 Member revision과 Book DELETE 전용 caller 권한을 잠금 아래 확인한다. 이 함수는 Core가 설치·소유하며
Go는 Auth 테이블을 수정하지 않는다.

키 선점은 현재 멱등 매핑 테이블의 OID와 owner·`deleteTradingBook`·key를 입력으로 하는 PostgreSQL
트랜잭션 advisory lock을 사용한다. 다음 호출은 같은 키의 잠금이 풀린 뒤 READ COMMITTED의 다음 문장에서
기존 요청을 확인한다. 선점만 한 트랜잭션에는 미완료 매핑이 남지 않는다. 신규 삭제 접수에서의 원 매핑 쓰기는
기존 unique 제약을 유지하면서 요청·세대·영향 기록과 같은 Tx에 넣는다. Go로 전환한 Book DELETE writer는
모두 이 잠금을 사용하며 기존 Kotlin writer의 종료가 전환 전제다.

[권위 경합](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/workflow_test.go)은 별도 Book 권한,
재호출 시 현재 Member의 재검증, 두 커밋 순서를 확인한다.
[멱등 키 경합](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/key_test.go)은 테스트 트랜잭션의
최종 매핑 쓰기를 사용해 advisory lock 대기, 승자 재호출, rollback에서의 키 해제, 다른 키의 독립 선점을 확인한다.
`PrepareBook`은 원격 권위 조회나 실제 신규 접수 저장을 실행하지 않는다.

[PostgreSQL 검증](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/admission_test.go)은 Core 저장 형식의
격리 fixture에서 원 hash/ID의 replay, Root 제거 뒤 현재 상태·체크포인트, ARCHIVED, foreign·retained tombstone,
손상 매핑과 Tx 누락을 검증한다. [실제 잠금 경합](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/guard_test.go)은
삭제 표식의 커밋과 롤백을 각각 재현한다.

## 인증된 Go 삭제 접수

[`NewBookDeletionIngress`](../../../internal/bootstrap/book_deletion.go)는
`trading-review:owner:books:delete` 위임과 `core-api`의 삭제 전용 권한을 검사한다.
기존 TLS authority Client가 check ID, token hash, actor, scope와 승인된 policy revision을 검증한다.
입력에는 Book ID와 키만 받으며 Command의 owner는 검증한 위임에서 가져온다.

첫 Tx는 Member → 키 → 기존 요청 또는 현재 Book을 잠근다. 기존 요청이 있으면 새 ID 할당 없이 반환한다.
신규 후보는 Tx를 닫고 Snowflake를 발급한 뒤, 같은 승인 revision으로 Member와 키, 현재 Book을 다시 검사해
접수한다. 키 경합에서 기존 요청이 나타나면 원 요청으로 수렴한다. ID 발급 단계의 실패는 접수 불명과
구분하며, 접수 Tx의 COMMIT 응답 유실은 원 키로 복구할 수 있는 `ErrOutcomeUnknown`으로 전달한다.

[전용 위임 검증](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md#삭제-전용-인증과-접수)은
격리 TLS authority와 PostgreSQL에서 실행했다.

## 내부 HTTP와 응답

[`NewBookDeletionHTTP`](../../../internal/bootstrap/book_deletion_http.go)는 인증된 접수 capability에
`DELETE /internal/trading-review/v1/books/{bookId}`를 연결한다. TLS, 단일 멱등 키, canonical 양수 int64
경로와 본문·query 금지를 적용한다. 동일 audience의 서명된 다른 scope는 ADR-094의 semantic plan에 따라
`403 CALLER_NOT_ALLOWED`로 거절한다. 잘못된 서비스 자격과 위임은 각 `401` 오류를 반환한다.

신규와 같은 키 재호출은 모두 `202`이며, 응답에는 요청 ID와 현재 삭제 상태, 원 count를 담는다. Primary,
Object, Compute Runtime의 완료 상태는 기존 Core와 같은 필수 checkpoint 묶음을 확인해 투영한다.
Book의 backup 상태는 `IN_PROGRESS`와 저장된 due time을 사용한다. 보관 스키마에 시작 시각이 없어
`startedAt`은 `null`이다. 오류는 코드·메시지·trace ID·retryable만 반환한다.
[HTTP 검증 기록](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md#내부-http-접수와-응답)을 따른다.

Go는 격리 핸들러를 준비했다. [Core #191](https://github.com/refinvest-dev/core-api/pull/191)에서 중계를 준비하고
기존 상태 GET과 Go 접수의 호환성을 확인했다. Main의 명시 선택과 실제 Worker 삭제 검증은 남아 있다.

## 신규 요청 저장과 모듈 참여

[`AdmitBook`](../../../internal/workflow/application/deletion/admit_book.go)은 Workflow가 시작한 한 Tx에서
`PrepareBook`을 호출한다. 기존 요청이면 저장된 receipt를 반환한다. 신규 요청이면 Tx 밖에서 할당한 Snowflake
ID를 쓰고, Record 소유 Reprocessing과 Analysis의 inventory를 확정한 다음 세 참여자의 저장을 모두 수행한다.
각 inventory는 고정한 논리 Run count와 같은 Tx에 해당 범위를 저장하는 함수를 함께 제공한다. 실제 빈 집합은
저장 함수를 동반한 0으로 표현한다. 참여자가 없거나 count의 근거를 저장할 수 없으면 접수에 실패한다.

[Record 저장](../../../internal/modules/tradingrecord/deletion/internal/adapter/postgres/bookdeletion/write.go)은 기존
Core 테이블에 `REQUESTED` 요청, `REQUEST_TIME_SNAPSHOT` count, Book 상태·세대, tombstone과 원 키 매핑을 저장한다.
요청·접근 차단 시각은 잠금 확보 후 PostgreSQL에서 정한다. 기존 backup due 계약의 30일을 유지한다.
[Record workset](../../../internal/modules/tradingrecord/deletion/internal/adapter/postgres/bookdeletion/workset.go)은
Session·Artifact·Revision의 저장 개수를 원 count와 대조하고, Normalization의 현재·이전 attempt, dispatch,
copy 범위를 보존한다. workset 표식은 영향 범위 고정을 뜻한다. Worker의 취소·grant 정리·실제 부재 검증과
완료 checkpoint는 별도다. 이 경로는 외부 Compute·Object Storage를 호출하지 않는다.

Workflow는 commit 성공 뒤 receipt를 반환하며 참여자가 하나라도 실패하면 원 키 매핑을 포함해 전부 rollback한다.
[`bookdeletion` PostgreSQL 테스트](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/write_test.go)는
테스트 참여자로 동일 키 동시 요청, Analysis 저장 실패, 지연 제약에 의한 commit 실패를 검증한다.

## 모듈이 소유하는 Run 식별자와 정리 작업

[`NewBookDeletionAdmission`](../../../internal/bootstrap/book_deletion.go)은 같은 Runner의 Scope에 Record 접수,
Record의 Reprocessing inventory, Analysis inventory를 연결한다. Workflow가 Book Guard를 얻은 뒤 두 모듈은
자기 Run 식별자 테이블의 owner와 Book을 일치시켜 count를 얻는다.

| 저장 자료 | 소유권과 제약 |
|---|---|
| [Analysis Run 식별자와 workset](../../../migrations/analysis/0003_run_identities_book_deletion_inventory.sql) | Analysis가 소유한다. Run ID는 양수 int64이며 owner와 Book 관계는 Record Book의 복합 FK로 확인한다. |
| [Reprocessing Run 식별자와 workset](../../../migrations/tradingrecord/0014_reprocessing_deletion_inventory.sql) | TradingRecord가 소유한다. 한 논리 Run ID가 요청 시점 count에 한 번만 포함된다. |
| 각 모듈의 정리 작업 | 새 요청 ID, owner, Book, 삭제 세대, count를 workset에 저장한다. 각 Run ID를 요청에 연결하고 원 Run row가 지워진 뒤에도 작업 대상 ID를 보존한다. |

참여자는 새 receipt의 Book·세대·count를 검증한 뒤 같은 Tx에서 `INSERT … SELECT`로 workset과 Run별 작업을
저장한다. 쓴 행 수와 원 count가 다르면 전체 접수를 rollback한다. 빈 집합에서도 workset 한 건을 저장한다.
테이블 부재나 저장 실패는 접수 오류다. 같은 키 재호출은 보관된 요청에서 원 count를 읽는다.

SQL은 격리 PostgreSQL에서 검증하는 물리 후보다. 향후 Run 접수·정리는 같은 Book Guard에서 identity와 해당
업무 상태를 같은 Tx로 관리해야 한다. 실제 Run 접수 저장소, 기존 데이터의 catalog coverage, private 입력과
attempt/result의 정리 근거, 전체 writer·중첩 control fence, 운영 migration 및 Worker 완료 검증이 남아 있다.

## Run 식별자의 등록과 삭제 경합

두 식별자 테이블은 [Record가 소유한 PostgreSQL 등록 Guard](../../../migrations/tradingrecord/0011_run_identity_guard.sql)를
공유한다. 함수는 같은 스키마의 Core 호환 baseline에 먼저 설치한다. 신규 식별자의 INSERT는 READ COMMITTED Tx에서
owner로 제한한 Account → Book 순서로 잠근다. 대기 중 삭제가 커밋될 수 있으므로 잠금 뒤 두 상태와 tombstone을 확인한다.
기존 identity의 ID·owner·Book 변경은 거절한다.

Run 업무 접수는 원 권위와 source/버전·실행 조건을 확인하고, 논리 키나 child row를 잠그기 전에 Record Guard를 잡는다.
식별자·Run 본체·멱등 매핑·Dispatch는 같은 Tx에서 저장한다. SQL 등록 Guard는 이 중 Book membership을 보호하며,
접수 정책과 권위 확인은 각 Use Case가 담당한다. [두 커밋 순서의 검증](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md#run-식별자-등록과-삭제의-커밋-순서)을 따른다.

## PostgreSQL 검증 순서

1. Core가 실제로 생성한 기존 `deleteTradingBook` 매핑과 request를 보존한 fixture에서 시작한다.
   ACTIVE/ARCHIVED 네 조합, 다른 owner, retained tombstone, Root가 사라진 replay, 고정 `LEGACY_PARTIAL`을 확인한다.
2. Authoritative Member·namespace·Account→Book과 영향 범위에 필요한 control fence를 같은 Tx에서 확인한다.
   같은 키의 동시 호출, 다른 키의 삭제 경합, Member 차단과 접수의 두 커밋 순서에서 관측 결과를 비교한다.
3. Import/발행·삭제가 선행하는 두 순서를 각각 실제 DB에서 재현한다. Request-time count와 영향 범위를
   검증하고 Analysis 쓰기 실패 시 generation·tombstone·request·양 모듈의 영향 기록과 mapping이 모두 rollback되는지 확인한다.
   [Scope Guard 검증](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md)에서 Go Import와 실제 Record 접수의
   두 커밋 순서 및 삭제 rollback 순서를 확인했다. Artifact·발행과 운영 Run 참여자의 경합 검증은 남아 있다.
4. [COMMIT 응답 유실과 같은 키 복구](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md#commit-응답-유실과-같은-키-복구)에서
   커밋 성공 후 응답 차단과 커밋 전달 전 연결 종료를 각각 재현했다. Record와 테스트용 양 참여자의 접수 결과가
   하나의 요청과 세대로 수렴하는 것을 확인했다. 접수 후 선점과 재개는
   [Worker lease 검증](../../../engineering/BOOK_DELETION_WORKER_LEASE.md)을 따른다.

공개·내부 OpenAPI 및 Member authority의 프로파일은 [Context #100](https://github.com/refinvest-dev/context/pull/100)에
반영됐다. 운영 활성화에는 신뢰할 수 있는 Run 접수 저장소와 실제 Core에서의 위임 발급·중계가 필요하다.
전환은 기존 Core의 read-only status GET 호환 또는 함께 전환할 status 경로와 Go Worker의 실제 처리 증거가 준비된 뒤 진행한다.
