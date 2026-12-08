# Book 삭제 Worker의 선점과 진행 재개

[ADR-094](https://github.com/refinvest-dev/context/blob/8b67f4905082269db59c8e160b672a1d50ecd609/docs/TRADING_REVIEW_DELETE_BOOK_POLICY.md)와
[WUC-03 실행 설계](../docs/design/workflow-deletion-storage/execution-and-checkpoints.md)의 첫 구현이다.
[NewBookDeletionWorker](../internal/bootstrap/book_deletion_worker.go)가 기존 pool과 Runner를 사용해
Workflow에 Record의 Tx-bound 선점과 checkpoint 조회를 연결한다.

## 선점과 재개

1. PostgreSQL의 `next_attempt_at` 순서로 실행 가능한 행 하나를 선택한다. 같은 시각이면 요청 시각과 ID로 정렬한다.
   `FOR UPDATE SKIP LOCKED`로 다른 트랜잭션이 잠근 행을 건너뛴다.
2. 기존 Record·Reprocessing 작업 집합과 원 tombstone으로 Go가 접수한 원 Book 요청을 확인한다.
   Reprocessing 표식은 owner·Book·generation·원 count가 일치해야 한다. 접수 시 이 표식은
   Analysis 정리 의도와 함께 커밋된다. Analysis의 실제 작업 범위와 부재는 후속 단계에서 해당 모듈이 확인한다.
3. `execution_lease_token`에 매번 새로운 UUID를 저장하고 PostgreSQL 시각으로 `execution_lease_expires_at`을 계산한다.
   Workflow는 커밋 후 lease를 받는다. 커밋 응답이 유실되면 lease를 반환하지 않는다.
   DB에 남은 선점은 만료 뒤 다른 Worker가 이어받을 수 있다.
4. 재개 조회는 같은 statement에서 요청 ID·owner·Book·generation·phase·version·토큰과 DB 기준 만료를 확인한 뒤
   저장된 component checkpoint만 읽는다. Book 행 제거 뒤에도 원 tombstone과 workset을 참조한다.
   후속 작업이 항목을 저장할 때는 별도 Tx에서 현재 lease와 control을 재검증해야 한다.

Go 접수에서 만든 작업 집합을 갖춘 원 요청이 대상이다. legacy coverage 미확정, remediation,
terminal 상태, scope 또는 workset 불일치는 선점 대상에서 제외한다. lease 기간은 호출자가 넘기는 양의 정수 밀리초다.
운영 기본값은 Worker Main을 연결할 때 정한다. 선점은 lease 토큰과 만료 시각 두 필드만 갱신한다.

## 검증과 후속 범위

[격리 PostgreSQL 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/worker_test.go)는 실제 Go 접수에서 시작한다.
행 잠금 건너뛰기, 동시 선점 한 건, 만료·이전 토큰·다른 version의 재개 거절, Book 제거 뒤 checkpoint 재개,
일치하지 않는 workset 제외와 실제 PostgreSQL COMMIT 응답 유실 후 lease 만료 복구를 검증한다.
진행·Book 제거는 테스트 fixture가 구성했다.

부모 Guard와 현재 lease를 확인하는 [Normalization 작업 계획](BOOK_DELETION_RUNTIME_PLAN.md)을 후속으로 연결했다.
Tx 밖 정리 호출, 항목 증거와 다음 상태의 조건부 저장, Worker Main 활성화, DB 인계와 운영 lease 설정은 후속 범위다.
