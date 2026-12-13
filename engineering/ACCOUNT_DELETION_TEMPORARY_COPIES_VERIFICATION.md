# Account 삭제의 임시 사본 정리와 체크포인트

[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의
내부 Book은 [Account Worker](../internal/workflow/application/deletion/account_temporary_copies.go)가
Account 요청의 lease로 정리한다.

| 대상 | 실행 조건과 부재 확인 |
| --- | --- |
| Run workspace | 캡처한 Normalization attempt 전체의 Compute 부재 증거가 있을 때 기존 Core workspace fence 아래 실제 부재를 확인한다. |
| Session workspace | 업로드 journal에 미결 후보가 없어야 한다. Core와 Go의 준비된 저장소에서 임시 파일 부재를 확인한다. |
| Raw slot·Artifact | Session 부재, 미결 후보 부재 및 전체 source locator와의 대조가 필요하다. legacy Artifact 앞에는 같은 Raw slot의 부재가 필요하다. 원본은 보존한다. |
| Revision 사본 | 소유 Book·Session과 캡처한 Revision ID가 일치하는 파일과 workspace를 기존 fence 아래 정리한다. |
| 레거시 spool | 원 Account 요청에 한 번 기록한다. 인계받은 모든 Core temp root에서 공유 spool이 비었는지 확인하고 파일을 제거하지 않는다. |

계획과 결과 저장은 별도 트랜잭션이다. 내부 Book 작업에서 공유 Account 제어 행, Account, Book, 원 요청을
순서대로 잠근다. 파일 호출은 트랜잭션 밖에서 실행한다. 결과 저장은 현재 lease와 원 작업 집합, 항목의 선행 조건을 다시
확인한다. `PENDING`은 5초 뒤로 실행을 예약하고 실패 예산을 소모하지 않는다. `ABSENT`는 항목별 검증 시각과 lease
반환을 같은 트랜잭션에 저장한다. 다른 Book으로 진행할 수 있는 빈 계획은 lease를 유지한다.

`VerifyTemporaryCopies`는 Account 제어 행 아래에서 캡처된 내부 Book의 Session·Artifact·Revision·Run·attempt와
copy 작업 집합을 대조한다. 각 부재 증거와 공유 spool, 미결 업로드 후보와 하위 삭제를 확인한다. 독립 Book은 원 관계·
generation·version·완료 시각에 결속한 [검증 기록](ACCOUNT_DELETION_BOOK_DEPENDENCY_VERIFICATION.md)과
해당 요청의 유효한 `TEMPORARY_COPIES`가 모두 있어야 한다. 출처 미확인 Book이나 모듈 작업이 있으면 보류한다.

준비되면 Account의 `TEMPORARY_COPIES`와 lease 반환을 원자적으로 저장한다. 재선점 후에는 작업 집합과 근거를 다시
확인한다. 후속 primary purge는 독립 Book의 보존 증거를 다시 검증해야 한다.

[PostgreSQL와 임시 파일 시스템 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_temporary_copies_test.go)에서
대상 파일 정리·같은 Account 내 Book 분리·원본과 타 범위 보호, spool 정상 대기, 늦은 업로드 후보, 외부 호출 시 잠금 해제,
정합성 오류 및 체크포인트 실패 rollback, 독립 Book receipt와 재선점을 확인한다.
기존 작업 테이블·저장소 어댑터를 사용한다. Account Worker 프로세스 조립, 실제 서비스 E2E, Analysis·재처리 Run이
있는 요청의 사본 증거와 원본·키·primary 정리는 후속이다.
[별도의 `COMPUTE_RUNTIME` 집계](ACCOUNT_DELETION_COMPUTE_RUNTIME_VERIFICATION.md)는 Compute 부재를 확인한다.
Account 전체 작업 집합을 대조하는 SQL의 대규모 데이터 비용과 실제 스토리지 인계 범위는 별도로 검증해야 한다.
