# Account 삭제에 포함된 Book의 DB 정리

[`AccountWorker.PurgeInternalBookPrimary`](../internal/workflow/application/deletion/account_primary_purge.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 원 Account 요청으로
직접 정리하는 Book 전체를 `PURGING_PRIMARY`에서 한 트랜잭션에 처리한다.

1. 공유 Account 제어 행, Account 행, 대상 Book 행을 ID 순으로 잠근 뒤 원 요청의 상태·tombstone·token·version·기한을
   대조한다. 기존 `COMPUTE_RUNTIME`과 `TEMPORARY_COPIES`의 시각 및 현재 작업 집합을 다시 확인하고,
   Analysis와 재처리 작업이 없는 범위를 사용한다.
2. 캡처된 Revision마다 실제 Book·Session 관계를 저장한다. 원 Account 요청에 대상 Book·Session tombstone을
   연결하고, 독립 Book이 사용하는 것과 같은 Record 테이블 순서로 포인터·Ledger·정규화·grant·Artifact·Session·Book을
   정리한다. 독립 Book의 요청과 증거, 기존 `PENDING` ACK 및 외부 정리용 locator를 보존한다.
3. 대상 테이블의 부재를 확인하고 Account 행을 다시 대조한다. Book별 generation·부재 시각과 Account lease 반환을
   같은 트랜잭션에 저장한다. 한 항목이라도 실패하면 Book 제거와 포인터 및 tombstone 변경도 롤백한다.

[Record 마이그레이션 0006](../migrations/tradingrecord/0006_account_internal_book_primary.sql)은 Book별 DB 부재 기록과
Revision의 보존 관계를 추가한다. COMMIT 응답을 잃으면 새 lease로 원 작업 관계·tombstone·실제 DB 부재를 다시 확인한다.
Account 행과 요청은 `PURGING_PRIMARY`에 머문다. [내부 Book의 원본과 키 접근 정리](ACCOUNT_DELETION_INTERNAL_RAW_STORAGE.md)는
DB 부재 증거를 소비한다. 최종 [Account `PRIMARY_DATA`](ACCOUNT_DELETION_PRIMARY_DATA.md)를 확정하려면
내부 Book의 파생 결과 부재까지 확인해야 한다.

[격리 PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_internal_primary_test.go)은
Session 없는 Book, 독립 Book이 섞인 범위, 타 Account·외부 locator 및 ACK 보존, 영속 근거 불일치,
lease 만료·쓰기 실패 rollback, COMMIT 응답 유실을 다룬다.
[Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)이 이 정리를 호출한다. 실제 서비스 E2E는 후속이다.
대상 Book 전체를 한 트랜잭션에 처리하므로 대형 Account에서의 잠금·lease 예산은 운영 활성화 전에 검증해야 한다.
