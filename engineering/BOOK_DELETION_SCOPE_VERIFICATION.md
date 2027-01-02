# Book 삭제 접수를 위한 Scope Guard 검증

[Account·Book 통합 전환 리허설](https://github.com/refinvest-dev/integration/pull/78) 이후,
Book 삭제가 기존 Book 재호출과 Import 접수에 사용하는 잠금 경계를 정리했다.
현재 Go의 Book 생성 경로와 Import 접수 경로가 [공통 PostgreSQL 구현](../internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope/locks.go)을 사용한다.

## 잠금과 읽기 시점

| 소비자 | 잠금과 확인 |
|---|---|
| 신규 Book 생성 | 요청에서 받은 Account를 owner로 제한해 잠근 뒤 tombstone과 현재 상태를 확인한다. |
| Book 생성 재호출 | 원 요청의 Account를 잠근 뒤 그 요청에 매핑된 Book을 잠근다. 두 row의 관계와 현재 상태를 검증한다. |
| 신규 Import·재호출 | owner로 제한한 첫 Book 조회로 Account ID를 찾는다. Account를 잠근 뒤 Book을 잠그고 관계·owner·venue·상태를 다시 검증한다. 첫 조회에서 찾지 못한 Book도 보관 중인 owner tombstone이 있으면 삭제로 판정한다. |

공통 구현은 같은 [Tx-bound Scope](../docs/adr/0001-transaction-bound-capabilities.md)에서 owner로
제한한 `FOR UPDATE`와 tombstone 확인을 수행한다. 삭제 트랜잭션이 커밋될 때까지 기다린 호출은
READ COMMITTED의 다음 문장에서 tombstone을 확인한다. Book·Import의 상태 허용 범위와
부재·삭제·저장 손상 오류는 각 Store와 Use Case가 해석한다.

## PostgreSQL에서 삭제 표식을 사용한 초기 경합 검증

기존 Go Import Use Case와 [격리 PostgreSQL fixture](../internal/testsupport/accountbook/database.go)를
사용했다. 별도 트랜잭션으로 Account→Book 순서로 잠근 뒤 Book 상태와 owner tombstone을 조작하고,
`pg_blocking_pids`로 Import의 대기를 관측한다.

| 삭제 트랜잭션의 결과 | 기다린 Import에 대한 확인 |
|---|---|
| Book 상태·세대 커밋 | 신규 Import 차단. 새 Session과 멱등 매핑 없음 |
| Book row가 ACTIVE인 상태에서 owner tombstone 커밋 | 기존 키의 재호출 차단. 기존 Session과 원 매핑 보존 |
| Book 상태·세대와 tombstone 롤백 | 신규 Import 허용. Session과 매핑이 각각 한 건씩 저장 |

이 테스트의 SQL은 상태와 tombstone을 재현한다. 잠금 조건과 오류 판정은
[테스트 코드](../internal/modules/tradingrecord/tests/integration/importcreate/book_scope_test.go)에 기록했다.

## 실제 Import·삭제 접수 간 경합

[경합 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/book_delete_race_test.go)는
격리 PostgreSQL에서 Go `importing.NewAdmission`과 `AdmitBook`을 함께 호출한다. Book/Account 잠금과
Import 원 매핑·pin origin·Session, 삭제 요청과 Record workset에는 각각 실제 저장 경로를 사용한다.
Core Member 권위와 Analysis·Reprocessing inventory에는 테스트 fixture를 사용한다.
Import INSERT 및 삭제의 후속 참여 단계에서 트랜잭션을 잠시 유지하고 `pg_blocking_pids`로 양쪽의 대기를 확인한다.

| 먼저 진행한 Tx | 실제 PostgreSQL 검증 결과 |
|---|---|
| Import가 커밋 | 뒤이어 잠금을 얻은 삭제 요청의 Session count가 1이다. workset의 Session ID가 커밋된 Import 원 매핑과 일치한다. |
| 삭제가 커밋 | 기다리던 Import에 삭제 오류가 반환된다. Session·pin origin·Import 원 매핑이 새로 생성되지 않는다. |
| 삭제가 롤백 | 기다리던 Import가 성공한다. 삭제 요청·workset·tombstone이 남지 않는다. |

Import 접수 커밋 후 응답을 만들기 위한 별도 조회가 뒤늦게 시작되면 먼저 커밋된 삭제 차단을 확인할 수 있다.
Import 선행 시나리오에서는 Session과 원 매핑, 삭제 workset의 영속 상태로 접수 순서를 확인한다.

## COMMIT 응답 유실과 같은 키 복구

[복구 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/commit_recovery_test.go)는 격리 PostgreSQL에서
`AdmitBook`과 실제 Record 저장 경로에 연결된다. Core Member 권위와 Analysis·Reprocessing 참여에는 기존 fixture를 쓴다.
[연결 장애 도구](../internal/testsupport/postgres/commit_wire.go)는 접수 SQL이 끝난 뒤 COMMIT 전송 지점에서 동작한다.
pgx가 인자 없는 COMMIT을 simple query로 전송하므로 업무 SQL의 query mode는 호출자 구성대로 유지한다.

| 장애 지점 | 같은 키 재호출 전의 DB 상태 | 같은 키 재호출 |
|---|---|---|
| PostgreSQL이 `COMMIT` 완료와 idle 상태를 반환한 직후, pgx에 응답 전달 전 | 원 요청과 Tombstone·멱등 매핑·Record workset·fixture 정리 의도가 한 트랜잭션의 결과로 조회된다 | 신규 ID와 inventory 없이 원 요청을 반환한다 |
| COMMIT을 PostgreSQL로 보내기 전에 연결 종료 | Book은 ACTIVE, 세대와 version은 0이다. 요청·Tombstone·멱등 매핑·workset·fixture 정리 의도는 모두 비어 있다 | 같은 키의 새 접수가 성공하고 다음 호출에서 그 요청을 반환한다 |

첫 호출은 두 경우 모두 `database.ErrCommitUnknown`과 빈 receipt를 반환한다. 독립 연결에서 재호출 전후를 관찰했다.
최종 Book 세대와 version은 각각 1이고 요청·Tombstone·매핑·workset은 한 건씩 저장된다. 요청 시점 count와
Record 정리 대상, 양쪽 fixture 정리 의도가 같은 요청에 연결된다.

2026-12-07 로컬 PostgreSQL에서 두 장애 시나리오를 각각 5회 반복해 통과했다. 공개 HTTP 응답, 운영
Analysis·Reprocessing 저장소와 Worker의 실제 정리는 별도 수용 범위다.

## 모듈 저장소를 통한 Run inventory

[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/run_inventory_test.go)는
격리 PostgreSQL에 [Analysis identity migration](../migrations/analysis/0003_run_identities_book_deletion_inventory.sql)과
[재처리 migration](../migrations/tradingrecord/0014_reprocessing_deletion_inventory.sql)를 설치하고 실제
[`NewBookDeletionAdmission`](../internal/bootstrap/book_deletion.go)을 호출한다. 기존 Core 호환 Record
스키마와 Member 권위 fixture를 사용한다. 두 Run 식별자 테이블에는 합성 입력을 넣고, count와 정리 작업 저장은
각 모듈의 Adapter가 수행한다.

| 검증 | 관측한 결과 |
|---|---|
| 대상 Book과 같은 owner의 다른 Book, 다른 owner의 Book에 각각 Run을 저장 | 대상 Book의 Analysis ID 두 건과 Reprocessing ID 한 건만 원 count와 작업에 기록했다. 다른 Book은 ACTIVE를 유지했다. |
| 각 Run 테이블을 하나씩 빠뜨린 상태와, 두 테이블이 실제로 빈 상태 | 테이블 부재는 접수 오류이며 상태와 키가 남지 않았다. 빈 집합을 확인한 요청은 count 0과 두 workset을 저장했다. |
| Analysis 정리 작업 INSERT의 제약 실패 | 앞서 쓴 Record 요청·차단·세대·멱등 매핑과 Reprocessing 작업까지 모두 rollback됐다. 두 모듈의 기존 Run은 보존됐다. |
| 원 Run 식별자 제거 뒤 같은 키 재호출 | 원 ID와 count를 반환했고 이미 저장된 정리 작업과 Book 세대가 유지됐다. |

이 연결 범위는 논리 Run ID와 정리 의도다. Run 접수·발행 및 Worker에서 실제 Run, attempt, 결과와 외부
리소스를 다루는 경로는 [Book 접수 설계](../docs/design/workflow-deletion-storage/book-admission.md#모듈이-소유하는-run-식별자와-정리-작업)의 남은 조건을 따른다.

## Run 식별자 등록과 삭제의 커밋 순서

[Record 등록 SQL](../migrations/tradingrecord/0011_run_identity_guard.sql)을 두 모듈의 식별자 테이블에 연결했다.
[경합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/run_membership_guard_test.go)는
실제 PostgreSQL INSERT와 Go의 `NewBookDeletionAdmission`을 각자 다른 연결에서 실행한다.
`pg_blocking_pids`로 같은 Account→Book 잠금에서 상대 Tx가 기다리는 것을 확인했다.

| 먼저 커밋된 Tx | 검증 결과 |
|---|---|
| Run 식별자 등록 | 대기하던 삭제 요청의 Analysis·Reprocessing count가 각각 1이었다. 두 workset에 원 Run ID가 기록됐다. |
| Book 삭제 접수 | 차단과 세대 1, 원 count 0이 커밋됐다. 대기하던 Analysis INSERT와 Reprocessing INSERT는 각각 거절됐고 Run 행과 작업 행은 생기지 않았다. |

owner가 다른 Book, 상태가 ACTIVE여도 남아 있는 tombstone, 기존 Run ID 변경, READ COMMITTED 밖의 INSERT도
거절됐다. SQL은 격리 DB의 물리 후보다. 전체 Run 접수·Dispatch, 운영 마이그레이션, purge 및 실제 부재는 후속 범위다.

## 삭제 전용 인증과 접수

[격리 수용 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/ingress_test.go)를 실제
Go 접수와 PostgreSQL, RS256 위임 및 TLS 권위 fixture에 연결했다. 합성 권위가 승인한 revision은 Record가
실제 접수 Tx에서 다시 확인했다.

- 생성 위임과 삭제 권한 없는 caller를 차단했다. 응답 scope가 원 요청과 다른 authority 응답도 거절했다.
- 신규 접수는 ID를 한 번 할당했고, 같은 키는 새 ID 없이 원 요청을 반환했다. Member 차단이 커밋된 후 재호출은 거절됐다.
- ID 발급 단계에서 Member를 차단하면 최종 Tx도 접수를 거절했다. ID 발급 단계의 COMMIT 결과 불명은 저장 불가로 분류했다.
- PostgreSQL의 접수 COMMIT 응답을 끊자 `ErrOutcomeUnknown`을 반환했다. 같은 키로 원 ID와 세대를 복구했다.

이 증적은 Go in-process 입구의 인증·접수 범위다.

## 내부 HTTP 접수와 응답

[Book DELETE HTTP 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/http_test.go)는
실제 TLS listener에서 Go 핸들러, 위임 권위 fixture, PostgreSQL 접수를 연결했다.

| 시나리오 | 관측 결과 |
|---|---|
| 신규 접수와 같은 키 재호출 | 둘 다 `202`. int64 상한 근처의 문자열 ID, 원 집계, UTC 시각, checkpoint 기반 진행 상태, `no-store`를 확인했다. |
| 기존 요청이 진행 중 실패하거나 Book과 Account가 제거된 뒤 완료된 요청 | 같은 키로 현재 `FAILED` 또는 `COMPLETED`를 `202`로 복구했다. 보관된 `LEGACY_PARTIAL`과 원 집계를 보존했다. |
| 다른 대상의 같은 키·차단된 Book의 새 키·타인의 Book | 각각 `409`, `410`, `404`를 반환했다. |
| 경로 별칭·overflow·query·본문·중복 키·권한 오류 | 입력 오류는 `400`, 생성 scope로 삭제 호출은 `403`, 잘못된 위임은 `401`이었다. 새 삭제 요청이 남지 않았다. |
| 커밋 완료 뒤 PostgreSQL 응답 유실 | `503 DELETE_BOOK_OUTCOME_UNKNOWN` 뒤 같은 키로 원 ID를 `202`로 복구했다. |

오류 응답의 trace ID와 권위 호출에서 새로 생성한 하위 span을 확인했다. 이 테스트는 전환 전 HTTP capability의
증적이다. Core 중계·status GET 호환성, API Main/Worker 활성화와 운영 권위 구성은 후속이다.

## 운영 연결 조건과 다음 순서

- 신규 Account 생성은 기존 Book subtree의 membership을 바꾸지 않는다. Book 생성은 Account 잠금을 사용하고 기존 Book의 생성 재호출은 Account→Book 잠금을 사용한다. 기존 Book subtree에 새 Session을 추가하는 현재 Go 쓰기 경로는 위 Import 경합에서 확인했다.
- Core에는 AnalysisRun·ReprocessingRun의 업무 저장소가 없다. Compute의 `trading_analytics_jobs`는 Compute 실행 소유 상태다.
  기존 삭제 요청의 count 열이나 Compute job을 업무 Run의 요청 시점 inventory로 삼을 수 없다. [Core inventory 구현](https://github.com/refinvest-dev/core-api/blob/7b246a7feadb89c0f0f9f280a484a50a6f060279/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt) · [Compute Analytics job 스키마](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/migrations/0016_create_trading_analytics_jobs.sql)
- [이관 순서](MIGRATION_PLAN.md)에 따라 Record의 Artifact·Normalization·Ledger 발행 writer와 정본 Run 저장소를 구현할 때 동일 Guard를 적용하고 각 membership 변경의 양방향 경합을 검증한다. Analysis·Reprocessing은 각 소유자의 inventory와 정리 의도를 같은 Tx에 연결한 뒤 운영 수용한다. 교차 범위 control fence, Worker의 실제 부재 및 HTTP 전환 조건은 [잠금 설계](../docs/design/workflow-deletion-storage/transactions-and-locks.md)와 [Book 접수 설계](../docs/design/workflow-deletion-storage/book-admission.md)를 따른다.
