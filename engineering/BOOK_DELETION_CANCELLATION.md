# Book 삭제의 취소 단계 시작

`BookWorker.BeginCancellation`은 ADR-094로 접수한 Book 삭제를
`REQUESTED`에서 `CANCELLING_JOBS`로 바꾼다.
[Book 접수 정책](https://github.com/refinvest-dev/context/blob/8b67f4905082269db59c8e160b672a1d50ecd609/docs/TRADING_REVIEW_DELETE_BOOK_POLICY.md) ·
[실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md)

## 전이와 재호출

1. Workflow의 짧은 Tx에서 Account → Book → 삭제 요청 순서로 잠근다. 계획과 같은 부모 Guard, 원 tombstone,
   고정 작업 집합, generation, 현재 lease 토큰과 version을 사용한다.
2. 잠금 뒤 PostgreSQL 시각으로 기존 lease의 만료와 접수 시점부터 24시간의 live purge 기한을 검사한다.
   조건부 UPDATE는 phase, version, `updated_at`만 갱신한다. 기존 lease 토큰과 만료 시각을 이어 쓴다.
3. Workflow는 커밋 뒤 새 version으로 `PlanNormalization`을 호출할 수 있다. 같은 원 lease를 다시 제시하면 현재 권위를
   확인한 뒤 DB에 저장된 phase와 version으로 조정한다. 같은 토큰의 정확한 다음 version이 이미 커밋된 경우 해당 lease를
   반환한다. 원 phase와 version이 현재라면 그 상태에서 전이를 시도할 수 있다.
4. 요청이나 lease 기한을 넘겼거나 같은 토큰의 권위를 잃으면 취소 전이에 진입할 수 없다.
   유효한 lease의 24시간 초과는 [실패 저장](BOOK_DELETION_EXECUTION_FAILURE.md)으로 이어진다.
   기존 요청이 가리키는 대상과 접수 시각은 원 receipt에서 읽는다.

취소 단계는 후속 정리를 허용하는 진행 상태다. [Compute 정규화 Run 확인](BOOK_DELETION_NORMALIZATION_RECEIPT.md)을
Run 단위 조건부 저장에 연결했다. Worker Main 전에는 나머지 정리와 프로세스 검증을 연결한다.

## 검증

격리 PostgreSQL에서 실제 Go 접수부터 선점·전이·계획까지 연결했다. 같은 키로 삭제 접수를 재호출해 공개 receipt가
`CANCELLING_JOBS`를 반환하는 것과 새 phase만으로 checkpoint가 생기지 않는 것을 확인했다.
만료 lease, 오래된 version, 부모 차단 요청은 기존 phase에 머물렀다.
Account 잠금 대기 중에 만료된 lease도 전이를 커밋할 수 없었다.
COMMIT 이후 응답 유실과 COMMIT 전 연결 유실은 각각 원 lease로 다시 호출해 한 번의 version 증가로 수렴했다.
[PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/cancellation_test.go)
