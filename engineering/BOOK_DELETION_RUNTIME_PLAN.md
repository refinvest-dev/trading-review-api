# Book 삭제의 Normalization 작업 계획

ADR-094의 Book 접수와 WUC-03의 실행 설계를 연결한다. `BookWorker.PlanNormalization`은
`CANCELLING_JOBS`의 기존 lease로 다음 Normalization Run 묶음을 읽는다.
[Worker 선점](BOOK_DELETION_WORKER_LEASE.md) · [실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md)

## 계획 Tx

1. owner로 제한한 Book에서 부모를 찾고 Account → Book → 삭제 요청 차례로 잠근다.
   부모는 ACTIVE 또는 ARCHIVED여야 한다. Book은 접수된 generation과 `DELETION_PENDING` 상태가 일치해야 한다.
   Book tombstone은 원 삭제 요청과 대조한다. 부모 차단, 관계 부재, 교차 범위 정리 판단이 필요한 경우 계획을 보류한다.
2. 잠금 뒤 PostgreSQL 시각으로 lease를 검사한다. 요청의 owner·Book·generation·version·phase·토큰을 대조하고
   기존 Record 작업 집합과 원 tombstone 결속을 확인한다. 제한된 목록을 읽은 뒤 반환 직전에도 lease를 재검증한다.
3. 원 작업 행의 미검증 attempt를 Run ID 순서로 선택한다. 한 Run의 모든 attempt가 같은 Session과
   source generation을 가리키는지 확인하고, 접수 때 고정한 Session 관계와 현재 Record Run을 대조한다.
   손상된 행이나 다른 Scope는 오류로 반환한다.

한 페이지는 1~100개 Run이다. 처리 증거가 커밋되면 현재 lease와 version으로 다음 페이지를 읽는다. Run ID와 Session ID,
불변 source generation을 반환하며, 상위 계획의 요청 ID와 scope generation으로 Compute 호출 identity를 만들 수 있다.
Compute job ID가 없는 Run도 같은 Run identity로 계획한다.
[Normalization runtime 삭제 계약](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9b5948caae85/docs/TRADING_RUNTIME_DELETION.md)

계획은 live Account·Book이 남아 있는 취소 단계의 읽기다. 실제 부재와 상태 전이는 외부 응답 검증과 현재 lease 아래의
별도 조건부 저장에서 판정한다. Account 중첩 삭제와 Book root 제거 후의 실행 control, late-write 차단,
Analysis·Storage 정리 계획은 각각 후속 범위다.

## 검증

격리 PostgreSQL에서 실제 Go 접수와 [Worker 취소 단계 전이](BOOK_DELETION_CANCELLATION.md) 뒤 계획을 검증한다. 여러 attempt의 Run 단위 묶음,
일관된 페이지 크기와 순서, 검증된 Run 제외, Compute job ID가 없는 Run, source와 scope generation 보존을 확인했다.
부모 삭제·tombstone 유실·version 변경·세대나 Session이 잘못된 작업을 거절했다.
Account 잠금 대기 중 다른 트랜잭션이 lease를 만료시킨 경합에서도 계획 결과는 반환되지 않았다.
[통합 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/runtime_plan_test.go)
