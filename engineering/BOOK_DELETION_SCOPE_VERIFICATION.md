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
격리 PostgreSQL에서 Go `NewImportAdmission`과 `AdmitBook`을 함께 호출한다. Book/Account 잠금과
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

## 운영 연결 조건과 다음 순서

- 신규 Account 생성은 기존 Book subtree의 membership을 바꾸지 않는다. Book 생성은 Account 잠금을 사용하고 기존 Book의 생성 재호출은 Account→Book 잠금을 사용한다. 기존 Book subtree에 새 Session을 추가하는 현재 Go 쓰기 경로는 위 Import 경합에서 확인했다.
- Core에는 AnalysisRun·ReprocessingRun의 업무 저장소가 없다. Compute의 `trading_analytics_jobs`는 Compute 실행 소유 상태다.
  기존 삭제 요청의 count 열이나 Compute job을 업무 Run의 요청 시점 inventory로 삼을 수 없다. [Core inventory 구현](https://github.com/refinvest-dev/core-api/blob/7b246a7feadb89c0f0f9f280a484a50a6f060279/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcDeletionScopeInventory.kt) · [Compute Analytics job 스키마](https://github.com/refinvest-dev/compute-api/blob/34dd189b458e379522014b68ef0a051e771b00d8/migrations/0016_create_trading_analytics_jobs.sql)
- [이관 순서](MIGRATION_PLAN.md)에 따라 Record의 Artifact·Normalization·Ledger 발행 writer와 정본 Run 저장소를 구현할 때 동일 Guard를 적용하고 각 membership 변경의 양방향 경합을 검증한다. Analysis·Reprocessing은 각 소유자의 inventory와 정리 의도를 같은 Tx에 연결한 뒤 운영 수용한다. 교차 범위 control fence, Worker의 실제 부재 및 HTTP 전환 조건은 [잠금 설계](../docs/design/workflow-deletion-storage/transactions-and-locks.md)와 [Book 접수 설계](../docs/design/workflow-deletion-storage/book-admission.md)를 따른다.
