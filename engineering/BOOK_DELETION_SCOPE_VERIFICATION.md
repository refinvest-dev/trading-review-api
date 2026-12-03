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

## PostgreSQL 경합 검증

기존 Go Import Use Case와 [격리 PostgreSQL fixture](../internal/testsupport/accountbook/database.go)를
사용했다. 별도 트랜잭션으로 Account→Book 순서로 잠근 뒤 Book 상태와 owner tombstone을 조작하고,
`pg_blocking_pids`로 Import의 대기를 관측한다.

| 삭제 트랜잭션의 결과 | 기다린 Import에 대한 확인 |
|---|---|
| Book 상태·세대 커밋 | 신규 Import 차단. 새 Session과 멱등 매핑 없음 |
| Book row가 ACTIVE인 상태에서 owner tombstone 커밋 | 기존 키의 재호출 차단. 기존 Session과 원 매핑 보존 |
| Book 상태·세대와 tombstone 롤백 | 신규 Import 허용. Session과 매핑이 각각 한 건씩 저장 |

이 테스트의 SQL은 상태와 tombstone만 재현한다. 실제 접수·영향 범위 저장·삭제 Worker의 수용 검증은 별도다.
잠금 조건과 오류 판정은 [테스트 코드](../internal/modules/tradingrecord/tests/integration/importcreate/book_scope_test.go)에 기록했다.

## Book 삭제 접수 연결 조건

- Go Book DELETE의 ARCHIVED 허용, 전용 위임·Member 권위 잠금과 원 요청 재호출은 ADR-094를 따른다.
  기존 Core의 ACTIVE-only 동작과 실제 위임 전환 조건은 [Go 구현 경계](../docs/design/workflow-deletion-storage/book-admission.md)에 기록했다.
- Workflow의 접수 Tx는 Record의 차단·세대·요청·매핑·고정 inventory와 Analysis의 차단·정리 의도를 함께 저장해야 한다. 현재 프로덕션 코드에는 이 공동 저장 경로가 없다. [삭제 접수·inventory 설계](../docs/design/workflow-deletion-storage/admission-and-inventory.md)
- 폐기·재처리·발행의 전체 writer 잠금 순서와 Analytics 실제 부재는 후속 검증 대상이다. [잠금 설계](../docs/design/workflow-deletion-storage/transactions-and-locks.md)
