# Account 삭제의 PRIMARY_DATA 확정

[`AccountWorker.PurgePrimary`](../internal/workflow/application/deletion/account_primary_purge.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 `PURGING_PRIMARY`에서
Account 행과 `PRIMARY_DATA`를 같은 트랜잭션에 처리한다. 빈 Book 범위, 원 독립 삭제 요청으로 정리된 Book,
원 Account 요청에 포함된 내부 Book을 각각의 증거로 확인한다.

1. 공유 Account 제어 행을 먼저 잠근다. Account 행이 있으면 owner·generation·`DELETION_PENDING`을 잠금 아래 대조한다.
   이후 원 요청·tombstone·`PURGING_PRIMARY`·token·version·만료를 확인한다. 첫 제거에는 요청 후 24시간 기한도 적용한다.
2. `COMPUTE_RUNTIME`·`TEMPORARY_COPIES`의 기록과 원 작업 집합을 다시 검증한다. 내부 Book에는
   [DB 부재](ACCOUNT_DELETION_INTERNAL_BOOK_PRIMARY_DATA.md), [원본·키 접근 부재](ACCOUNT_DELETION_INTERNAL_RAW_STORAGE.md),
   [파생 결과 부재](ACCOUNT_DELETION_DERIVED_RESULTS.md)가 필요하다. Analysis·재처리의 Account 작업 범위가
   비어 있는지 확인한다. 독립 Book마다 같은 트랜잭션에서 Record와 Analysis가 원 완료 receipt, 여섯 체크포인트,
   Object locator·키·파생 결과·DB 부재 근거를 다시 확인한다. 원 Book 체크포인트는 그 요청에 남긴다.
3. 현재 소유권·generation·상태가 일치하는 Account 한 행을 제거한다. Account 및 하위 Book 행의 부재를 확인한 뒤
   lease·기한을 다시 검사하고 `PRIMARY_DATA` 기록과 lease 반환을 원자적으로 커밋한다. 실패하면 행 제거도 롤백한다.

요청은 `PURGING_PRIMARY`에 머문다. 제어 행, Account tombstone, 멱등 매핑과 원 작업 집합을 보존한다.
새 lease로 선점하면 원 근거와 `PRIMARY_DATA`, 실제 행 부재를 재확인할 수 있다.
이미 커밋된 부재 증거는 원 기한이 지난 뒤에도 읽을 수 있고, 남은 의무가 있으면 기존 요청을 `FAILED`로 닫을 수 있다.

[격리 PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_primary_data_test.go)은
빈 Account, 독립 Book 완료 범위, 내부 Book 대기, 다른 Account·Member 보존, 독립 Book 키 증거 및 Account Analysis 불일치,
저장 실패·lease 만료 롤백과 COMMIT 응답 유실 복구를 다룬다. Book 외부 자원 부재는 fixture의 영속 증거를 사용한다.
[내부 Book 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_derived_results_test.go)은 부분 증거의 대기,
두 증거 확보 뒤 Account 행 제거, 저장 실패 rollback, 재선점과 원 receipt를 확인한다.
[`PURGING_OBJECTS` 전이와 완료](ACCOUNT_DELETION_COMPLETION.md)는 남겨 둔 제어 권한에서 원 근거를 재검증한다.
[Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)이 이 경로를 호출한다. 실제 서비스 E2E는 후속이다.
