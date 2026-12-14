# Account 삭제에 포함된 Book의 DERIVED_RESULTS

[`AccountWorker.VerifyInternalDerivedResults`](../internal/workflow/application/deletion/account_derived_results.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)에 따라
내부 Book의 DB 정리 뒤 원 Account 요청에 `DERIVED_RESULTS`를 기록한다.
접수 시 Analysis·재처리 작업 수가 0으로 확정된 범위를 처리한다.

1. 공유 Account 제어 행, live Account, 원 삭제 요청을 잠그고 현재 lease와 기한을 확인한다.
   내부 Book별 DB 증거, Book tombstone, 원 Session·Revision 관계와 실제 DB 부재를 확인한다.
2. 원 캡처 시점과 내부 Book의 사본 작업 집합을 대조한다. Revision 파일·작업 사본·legacy spool의 부재 증거는
   원 `TEMPORARY_COPIES`, Run·attempt의 부재 증거는 원 `COMPUTE_RUNTIME` 안에 있어야 한다.
   해결되지 않은 하위 삭제 요청과 새로 확인된 재처리 작업을 검사한다.
3. 같은 트랜잭션에 참여한 Analysis가 원 Account 범위의 작업 부재를 확인한다. 독립 Book은 Record와 Analysis에서
   원 완료 receipt와 각 부재 증거를 검증한다. 이후 Account의 `DERIVED_RESULTS` 기록과 lease 반환을 함께 커밋한다.

`DERIVED_RESULTS`와 [원본·키 접근 부재](ACCOUNT_DELETION_INTERNAL_RAW_STORAGE.md)는 서로 다른 순서로 기록할 수 있다.
[`PurgePrimary`](ACCOUNT_DELETION_PRIMARY_DATA.md)는 세 체크포인트와 현재 근거를 다시 대조한 뒤 Account 행 제거와
`PRIMARY_DATA`를 같은 트랜잭션에 기록한다. 행 제거 뒤에는 retained Account control에서 원 근거와 결과를 재확인한다.

[격리 PostgreSQL 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_derived_results_test.go)은
양쪽 처리 순서, 늦은 Revision 증거 거절, `PRIMARY_DATA` 저장 실패 시 행 제거 rollback, 재선점과 원 receipt를 확인한다.
고정 fixture의 Compute 및 사본 증거를 사용한다. [`PURGING_OBJECTS` 전이와 완료](ACCOUNT_DELETION_COMPLETION.md)에서도
원 파생 결과 증거를 확인한다. [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)이 두 단계를 연결한다.
