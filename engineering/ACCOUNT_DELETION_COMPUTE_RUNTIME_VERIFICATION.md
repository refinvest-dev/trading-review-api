# Account 삭제의 COMPUTE_RUNTIME 체크포인트

[`VerifyComputeRuntime`](../internal/workflow/application/deletion/account_compute_runtime.go)는
[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의 Account 요청을
`CANCELLING_JOBS`에서 검증한다. 공유 Account 제어 행, live Account, 원 요청 순으로 잠그고 tombstone·원
generation·lease token·version·기한을 확인한다.

- 내부 Book의 Session과 Normalization Run·attempt·dispatch 식별자는 접수 작업과 현재 행을 양방향으로 대조한다.
  Run의 원본 generation과 현재 Account 삭제 generation을 각각 확인한다. 접수 때부터 Run이 0건인 경우에도
  현재 범위와 캡처를 대조한다.
- [Run별 정리](ACCOUNT_DELETION_INTERNAL_NORMALIZATION_VERIFICATION.md)가 영속화한 부재 시각을 사용한다.
  같은 Run의 모든 attempt가 같은 시각으로 검증돼야 한다. Run 전체에 증거가 아직 없으면 대기한다.
  혼합·누락된 식별자, 부분 attempt 증거, 유효 범위를 벗어난 시각은 정합성 오류다.
- 독립 Book은 원 요청·generation·version·완료 시각에 결속된
  [검증 기록](ACCOUNT_DELETION_BOOK_DEPENDENCY_VERIFICATION.md)과 해당 요청의 유효한
  `COMPUTE_RUNTIME`이 필요하다. 연결이 불명확한 Book이나 미완료 하위 삭제, Analysis·재처리 Run 범위가 남으면 보류한다.

집계는 DB 안에서 수행한다. Account `COMPUTE_RUNTIME`과 lease 반환은 같은 트랜잭션에 기록한다.
기록 뒤에도 요청은 `CANCELLING_JOBS`다. 보류와 유효한 기록의 재확인은 현재 lease를 유지한다.
응답을 잃으면 새 lease로 선점해 저장된 체크포인트와 근거를 확인할 수 있다.
[`TEMPORARY_COPIES`](ACCOUNT_DELETION_TEMPORARY_COPIES_VERIFICATION.md)는 사본과 spool의 증거를 별도로 집계한다.

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_compute_runtime_test.go)는
두 Run의 부재 저장과 집계, 빈 범위, 누락·변조·늦은 attempt, 독립 요청의 version·component 변경, 모듈 작업 보류,
잠금 대기 중 lease 만료, 체크포인트 저장 실패와 COMMIT 응답 유실을 검증한다.
Compute 부재 응답은 fixture를 사용한다. [Account의 `PURGING_PRIMARY` 진입](ACCOUNT_DELETION_PRIMARY_PURGE_ENTRY.md)이
두 체크포인트와 현재 근거를 함께 확인한다. [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)은
이 체크포인트를 사용해 재시작 시 이미 확인한 Compute 호출을 건너뛴다.
Analysis·재처리 Run이 있는 범위의 부재 확인과 실제 서비스 E2E는 후속이다.
