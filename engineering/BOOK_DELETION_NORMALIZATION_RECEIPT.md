# Book 삭제의 Compute 정규화 Run 확인

`PrepareBookNormalizationWorker`는 `CANCELLING_JOBS`의 현재 lease로 정규화 Run 한 건을
계획하고 Compute의 삭제 확인 endpoint를 호출한다. [정규화 작업 계획](BOOK_DELETION_RUNTIME_PLAN.md) ·
[ADR-061/063 실행 계약](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_RUNTIME_DELETION.md)

## 호출과 결과 저장

1. 계획 Tx는 현재 lease와 접수 후 24시간 기한을 확인한다. 호출은 Tx 밖에서 실행하며, 두 기한 중 먼저 오는
   시각과 HTTP timeout으로 제한한다. 준비된 어댑터는 HTTPS와 기존 Compute 내부 API key 헤더를 사용한다.
2. HTTP 200의 JSON에서 Run ID, Session ID, 원본 generation, 삭제 요청 ID, scope generation을 그대로 대조한다.
   `ABSENT`에는 부재 확인 시각이, `PENDING`에는 1~60초 재시도 간격이 필요하다. 잘못된 응답, 연결 실패, 404와 충돌은
   결과 저장 권한을 부여하지 않는다.
3. 새 Tx에서 Account → Book → 요청을 잠그고 현재 lease·version·tombstone과 같은 첫 미완료 Run을 확인한다.
   `PENDING`은 `next_attempt_at`으로 연기한다. `ABSENT`는 같은 Run의 작업 행에 PostgreSQL 확인 시각을 기록한다.
   Compute가 같은 Run의 이전 부재 시각을 반환할 수 있으므로 작업 행에는 이번 응답을 확인한 시각을 사용한다.
   두 결과 모두 version 증가와 lease 반환을 같은 Tx에 저장한다. 결과 저장이 실패하면 lease 변경도 rollback된다.

한 번의 실행은 한 Run만 처리한다. `PENDING`의 delay는 해당 Book 요청의 다음 선점에 적용된다.
작업 행의 확인 시각은 정규화 Run의 증거다. [COMPUTE_RUNTIME 집계](BOOK_DELETION_COMPUTE_RUNTIME_CHECKPOINT.md)에서
고정 작업 집합과 대조해 전체 체크포인트를 확정한다. Analysis·재처리 범위가 있으면 별도 증거가 필요하다.

## 검증 범위

HTTPS fixture와 격리 PostgreSQL에서 `PENDING → ABSENT`, 큰 ID와 두 generation의 전달,
Compute 호출 중 Account 잠금 해제, 확인된 작업의 재호출 제외, 응답 중 lease 상실과 작업 행 저장 실패를 검증한다.
HTTP 404·409·redirect·응답 상한과 누락·중복·잘못된 identity의 거절도 확인한다.
[DB 통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/runtime_finish_test.go)

실제 Python Compute 프로세스와의 E2E는 [Integration #83](https://github.com/refinvest-dev/integration/pull/83)에 기록했다.
의존성 backoff와 만료 저장은 [Book 삭제의 재시도와 기한 초과](BOOK_DELETION_EXECUTION_FAILURE.md)를 따른다.
운영 Worker 스케줄링은 후속 범위다.
