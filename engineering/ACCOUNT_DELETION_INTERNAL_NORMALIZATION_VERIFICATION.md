# Account 삭제에 포함된 Book의 Normalization 정리

[ADR-096 적용 설계](../docs/design/workflow-deletion-storage/account-admission-and-coverage.md)의
`INTERNAL` 항목을 대상으로 [Account Worker](../internal/workflow/application/deletion/account_normalization.go)에
Normalization Run 정리를 연결한다.

1. 계획 Tx에서 Account 공유 제어 행, live Account, 내부 Book, 원 Account 요청 순으로 잠근다.
   접수 때 고정한 Book 관계·generation과 현재 행, Account tombstone, `CANCELLING_JOBS` phase,
   lease token·version·만료와 원 요청 기한을 확인한다.
2. 해당 Book의 Session·Run·attempt·dispatch의 현재 식별자를 접수 당시 작업 행과 대조한 후 미검증 Run 하나를 고른다.
   Compute는 원 Run·Session·source generation과 원 Account 삭제 요청 ID·generation을 받는다.
   독립 Book의 요청·lease와 사용자 Book DELETE 키를 사용하지 않는다.
3. Compute 호출은 DB Tx 밖에서 처리하며 lease 만료·원 요청 기한 중 이른 시각을 상한으로 삼는다.
   기존 TLS 클라이언트가 응답의 Run·Session·source generation과 Account 요청 ID·generation을 대조한다.
4. 결과 저장 Tx는 같은 권한과 Run을 다시 확인한다. `ABSENT`는 현재 Run의 모든 캡처된 attempt에 로컬 검증 시각을
   저장하고 lease를 해제한다. `PENDING`은 검증 증거를 추가하지 않고 기존 기한 내에서 다음 실행만 예약한다.
   의존성 실패는 호출자에 오류로 전달한다. 원 기한에 도달한 실행은 Account의 기존 `Defer`로 종결할 수 있다.

검증된 Run은 재선점 후 다시 호출하지 않는다. 호출 중 lease를 잃거나 결과 저장이 실패하면 부재를 확정할 수 없다.
결과 저장 COMMIT이 불명확하면 재선점 후 작업 행을 확인하고, 검증이 기록되지 않았으면 같은 Compute 요청 식별자로 재시도한다.
계획 결과가 비어 있으면 [Account Compute 집계](ACCOUNT_DELETION_COMPUTE_RUNTIME_VERIFICATION.md)가
원 작업 집합과 Run별 증거를 별도로 확인한다.

[격리 PostgreSQL 및 TLS fixture 검증](../internal/modules/tradingrecord/tests/integration/bookdeletion/account_normalization_test.go)은
다른 Book의 Run 보존, 원 요청과 다른 Compute 응답 거부, 정상 대기, DB 잠금 밖 호출, 시도별 부재 저장과 재개,
작업 행 누락·잘못된 scope·독립 요청·만료 lease 거부와 결과 저장 COMMIT 응답 유실을 다룬다.
결과 반환은 한 Run으로 제한된다.
선택한 Book의 전체 작업 집합을 대조하는 비용은 대규모 데이터에서 검증해야 한다.

이 단계는 기존 작업 테이블을 사용한다. [Account 임시 사본 정리](ACCOUNT_DELETION_TEMPORARY_COPIES_VERIFICATION.md)는
개별 Run 증거를 사용한다. [Account Worker 실행](ACCOUNT_DELETION_WORKER_RUNTIME.md)은 TLS Compute fixture와
로컬 저장소에서 이를 호출한다. 실제 Python Compute를 사용하는 Account E2E와 Analysis·재처리 Run이 있는
범위의 부재 증명은 후속이다.
