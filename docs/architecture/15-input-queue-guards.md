# 입력 scope와 Worker queue의 잠금 경계

상태: [Session·Artifact·queue 실험](../../engineering/INPUT_QUEUE_SPIKE.md)으로 일부 검증한
구현 후보. production schema·전체 잠금 규약·운영 Tx 최종 채택이 아니다.
[Guard 설계](13-locking-publication.md)와 [Tx-bound 조립](14-transaction-bound-composition.md)을 확장한다.

## 입력 권위

Account/Book만 확인하고 하위 Session·Artifact를 신뢰하지 않는다. 같은 Tx에서 owner·불변 parent
관계를 재검증하고, 현재 scope 차단·generation과 Artifact TTL/가용성을 확인한다.
기존 Run이 고정한 source identity는 삭제 뒤 현재 generation으로 갱신하지 않는다.

| 값 | 용도 | 변경 경계 |
|---|---|---|
| Run의 저장 입력/pin | 특정 승인 입력을 재현·결속 | 불변, 현재 scope 상태로 덮어쓰지 않음 |
| 현재 Book/Session Guard | 접수·발행의 현재 유효성 | 해당 삭제 scope의 authority |
| 현재 Raw 가용성/세대 | raw read·grant·관련 실행 무효화 | Raw 삭제/TTL, Book 전체 무효화와 구분 |
| lease owner/attempt/expiry | 현재 Worker의 저장 권한 | queue의 CAS/재선점, 사용자 권한 대체 아님 |

fixture의 artifact pin 배열과 Session generation은 경합 표본이다. 정본의 scalar
sourceDeletionGeneration·role/hash identity를 대체할 public contract나 DB schema로 채택하지 않는다.
실제 정상화 입력 매핑은 기존 정본과 실제 데이터 인계에 맞춰 확정한다.

## 잠금 순서 후보

```text
Account → Book → Session → Artifact(안정된 ID 순서) → Run → Dispatch
```

현재 실험은 상위 Account/Book을 모두 FOR UPDATE로 잡는 보수적 baseline이다. 서로 다른
Account를 한 명령에서 다룰 경우 등 다중 scope의 전체 정렬은 별도 검증한다. 다른 parent를 가진
row의 ID만 받아서 조용히 건너뛰거나 FK 자동 잠금만으로 owner/삭제 직렬화를 가정하지 않는다.

caller의 입력 순서와 잠금 순서는 다르다. 잠금용 ID 복사본만 정렬하고 저장 입력·role·정본
canonical order를 임의로 바꾸지 않는다. 실험은 역순 입력에서 첫 Artifact가 실제 대기하는 동안
두 번째 Artifact가 NOWAIT로 잠기는지 확인했다. parent의 배타 잠금만으로 정렬 검증을 대신하지 않았다.

## queue-only claim

```text
짧은 claim Tx
  Dispatch SKIP LOCKED → lease owner/attempt/expiry 저장 → COMMIT

새 업무 Tx
  저장 입력 identity 확인 → Scope/Session/Artifact → Run → Dispatch CAS → COMMIT
```

claim Tx 안에서 Account를 잡으러 가지 않는다. scope→queue 경로가 queue row를 기다리는 동안
claimer까지 scope를 기다리면 순환이 생길 수 있다. claim을 먼저 commit하고 새 Tx에서 scope부터
검증한다. queue claim은 새 업무 접수가 아니며 claim 성공만으로 Compute 제출을 승인하지 않는다.

실제 구현은 **외부 제출 전 승인**과 **결과 반영 전 재검증**을 모두 가져야 한다. 외부 Compute I/O는
DB Tx 밖에 둔다. 제출 사이에 삭제가 끼어드는 경우의 Compute tombstone·취소·응답 확인은 기존
runtime deletion 계약을 따른다. 이번 fixture는 Compute 없이 결과 반영 경계만 실행했다.

## identity와 lease를 함께 검증

ticket의 Book·generation을 그대로 믿고 잠금 scope를 선택하지 않는다. immutable Run metadata를
먼저 읽어 identity를 대조하고, 잠금 후 현재 상태와 Run/Dispatch를 다시 확인한다. ticket을 현재
generation으로 고쳐서 통과시키지 않는다. Session의 active Run도 함께 확인한다.

SQL의 최종 저장 조건은 owner·attempt·DB-clock expiry를 포함한다. 같은 Worker ID로 재선점해도
attempt가 바뀌므로 과거 Worker 결과는 거절한다. 영향 row 0은 성공이 아니며 결과/Run 변경을
rollback한다. CAS의 시점과 commit 응답 불명확성은 별개다. UNKNOWN이면 멱등 영속 상태를
조회하며, 외부 제출까지 포함한 전체 작업을 무조건 재실행하지 않는다.

lease 만료는 살아 있는 Compute process나 보유 payload의 부재 증거가 아니다. 삭제 완료는
실제 부재 확인과 각 component checkpoint를 필요로 하며 lease/CANCELLED/404로 대체하지 않는다.

## 삭제 inventory

부모 fence를 유지하면서 하위 row를 같은 계층·ID 순서로 잠그고 DB에서 count/target을 저장한다.
create/admission뿐 아니라 집합을 바꾸는 purge도 같은 규약에 참여해야 한다. 대량 target을 Go
slice로 모두 올리지 않는다. 현재 fixture의 INSERT SELECT·count는 작은 표본이며 production의
bounded capture·일곱 count/provenance·remediation/restore 제약은 별도로 설계한다.

이 inventory 변경과 parent 차단/generation·Analysis 상태는 같은 Tx에서 전부 commit/rollback한다.
정상 query 차단과 권한 있는 purge/ACK 제어 경로를 분리하는 기존 규칙은 유지한다.

## 적용 전 확인

- G01의 [ADR-0001](../adr/0001-transaction-bound-capabilities.md) 방향을 production에 포팅하고
  환경별 commit/rollback 장애·DB-only retry·관측/설정 검증.
- G02의 실제 schema/전체 참여 경로·queue 종류별 충돌·정렬/Index/lock budget.
- G03/G04의 child identity·최신 pointer·staging/ACK TTL 계약.
- G05/G06의 인증·wire·migration 인계와 실제 서비스 검증.

실험의 구조적 인터페이스·작은 함수 주입·nested internal 경계는 유지한다. prototype의
PENDING/COMPLETED·JSON metadata·테스트 TTL을 제품 상태/계약으로 복사하지 않는다.
