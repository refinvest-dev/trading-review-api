# Guard·잠금·발행 경합 설계

상태: 초기 SQL 설계안. [격리된 실험](../../engineering/SCOPE_GUARD_SPIKE.md)에서 보수적인
Account/Book fence를 일부 검증했다. 전체 production 경로의 최종 잠금 규약은 아니다.
현재 정본의 Account→Book→Session command 규약과 Core publication 구현을 출발점으로 한다.

## 잠금 범위와 순서 후보

아래는 scope 내부 순서다. public namespace fence와 Root-independent control carrier의 상대 순서는
[후속 통합 IT-T01](../design/importing-decisions.md#it-t01--공통-잠금-우선안-정합화)을 따른다.
새 우선안은 과거 실험의 검증 범위가 아니며 일반 Query·read-only replay에 일괄 쓰기 lock을 추가하지 않는다.

1. owner와 불변 parent 관계를 조회해 scope를 찾되 접근 허용으로 확정하지 않는다.
2. Account → Book → Session → Raw Artifact 순으로 필요한 상위/하위 scope를 확보하고 재검증한다.
3. 같은 단계 여러 row는 안정된 ID 순서로 잠근다. artifact_role 등 기존 정렬과 충돌 여부를 검토한다.
4. 업무 scope 뒤에 Run/dispatch/staging/result 등 mutable row를 정해진 순서로 잠그고 CAS한다.

이 순서는 conservative 후보이며 lock mode/Analysis row 세부 순서는 spike에서 확정한다.
모든 쓰기가 Account를 배타 잠금하면 같은 Account의 다른 Book도 직렬화된다. 처음에는 정합성
증명을 우선하고, shared parent/exclusive Book 등 최적화는 실제 conflict matrix를 검증한 뒤 한다.
FK 자동 잠금만으로 삭제·count·발행의 업무 직렬화를 보장한다고 가정하지 않는다.

## 참여 경로

| 경로 | 최소 Guard/재검증 | 결과 조건 |
|---|---|---|
| Book/Import 생성 | Account 또는 Account/Book | 부모 차단 뒤 신규 child 없음 |
| upload/grant 발급·소비 | Account/Book/Session/Raw | raw TTL·generation·단일 read와 owner 유효 |
| Normalization admission/retry/staging/발행 | Account/Book/Session, Raw 해당 범위 | Session active run·source generation 유효 |
| Analysis admission/발행/접근 | Account/Book, Revision와 연결 | Book 차단 뒤 신규 공개 없음 |
| Raw-only 삭제 | 상위 scope + 대상 Raw, 관련 Session | Raw만 무효화, 기존 Ledger/Analysis 보존 |
| Book/Account 삭제 | 대상 상위 scope와 영향 집합 | 이후 접수/발행/정상 접근 차단 |
| 재처리 준비/공개 | Account/Book + source/target scope | 요청된 child 전체를 공개, 복합 요청은 R2/A2 원자 공개 |

일반 query를 모두 FOR UPDATE로 바꾸지 않는다. 조회 시작 시 Guard 필터와 이미 시작한
query/기발급 URL의 별도 철회 정책을 구분한다. generation은 의미별 Raw/Book/불변 source 값을
구분하며 하나의 integer를 모든 취소 권한으로 재사용하지 않는다.

## Request-time Count와 Checklist

PostgreSQL READ COMMITTED에서는 statement마다 snapshot이 달라질 수 있다. 다음 절차를 검증한다.

1. 관련 write가 공유하는 scope fence를 확보한다. 잠금을 기다린 뒤 현재 owner/status/generation을 재조회한다.
2. fence가 유지되는 동안 하나의 DB 집계 statement로 요청 시점 count를 계산한다.
3. 같은 Tx에서 실제 대상 계획/checklist와 count/provenance·tombstone·request·Analysis 차단을 기록한다.
4. 이후 cleanup은 고정 계획/checkpoint를 소비하며 count를 다시 세어 덮어쓰지 않는다.

count 한 statement만으로 다른 statement의 checklist를 고정했다고 주장하지 않는다. 관계를 바꾸는
create/write뿐 아니라 purge/delete도 같은 scope fence에 참여하거나 동일 고정 집합으로 계산해야 한다.
Analysis/Reprocessing 저장이 추가되면 현재 Core의 zero count 구현을 확장한다.
bounded INSERT SELECT/checkpoint 범위 고정 등 메모리 제한을 유지한다. count는 실제 삭제 완료 증거가 아니다.

## Worker queue와 lock inversion

SKIP LOCKED는 dispatch/ACK/purge queue claim에만 사용한다. authoritative Guard를 건너뛰어
삭제/발행을 성공 처리하는 데 사용하지 않는다. queue row를 먼저 잡은 채 같은 Tx에서 Account를
잠그면 scope→queue 경로와 순환할 수 있다. claim Tx를 종료한 뒤 업무 Tx에서 scope부터 잡고
lease owner/attempt/generation을 재검증하는 흐름을 우선 검토한다.
lease 만료·stale owner의 저장은 affected row 0/CAS 실패로 처리한다.

## 필수 interleaving 증거

- 삭제가 scope를 먼저 확보: 대기 중 admission/publication은 최신 차단/세대를 읽고 거절.
- publication이 먼저 확보: 전부 공개 commit 후 삭제가 해당 결과를 count/checklist에 포함.
- count 중 Book/Session/Analysis 생성: fence 대기 후 차단 확인. phantom으로 count 누락 없음.
- count 후 DB 오류: 차단/count/checklist/Analysis 상태 모두 rollback.
- Raw-only와 Analysis 완료 경합: ledger/result 보존, Raw 관련 실행만 무효화.
- 두 publication/reprocessing: revision number와 pointer 정책의 uniqueness/CAS 보장.
- queue claim·purge와 publication 경합: lock inversion/무한 대기 없이 fencing·bounded retry.

deadlock/serialization 실패의 retry는 외부 I/O 없는 전체 DB 단위에 한정하고 신규 Tx에서 수행한다.
Commit 결과 불명확은 같은 방식으로 재실행하지 않고 멱등 상태를 확인한다.

기존 acceptance 대응은 TR-ACC-REPROCESS-009(기존 결과 유지), 010(latest 원자 변경),
011(재처리 중 삭제), TR-ACC-DELETE-013(늦은 결과)을 포함한다. 새 Tx scope 수명·queue inversion
등 구현 검증은 이들 제품 시나리오에 더해 별도 기술 테스트로 둔다. 기존 ID를 새 뜻으로 재사용하지 않는다.

공식 근거: [PostgreSQL isolation](https://www.postgresql.org/docs/current/transaction-iso.html),
[explicit locks](https://www.postgresql.org/docs/current/explicit-locking.html).
실제 설치 버전의 동작·lock timeout·계획/인덱스를 검증한 후 이 후보를 확정한다.

## 제어 경로와 count 안정성

삭제 후 purge·ACK의 권한은 ACTIVE 조건이 아니라 검증된 DeletionRequest/Outbox/lease에서 나온다.
Guard/row 잠금 순서는 유지하되 차단을 이유로 모든 제어 작업을 거절하지 않는다.
checkpoint만 갱신하는 작업과 count 대상 집합을 바꾸는 실제 purge를 구분하고 후자는 scope fence에
참여해야 한다. 고정 target list로 대체할 경우도 새 요청의 inventory와 공유 row 경합을 증명해야 한다.
최종 lock mode·전체 순서는 아직 검증 전이다. 실험에서는 같은 fence와 검증된 삭제 request로
Analysis purge를 진행하고, 정상 발행 차단·원래 count/target 보존을 확인했다. ACK/queue/외부
부재 확인·Book 전체 purge 완료까지 검증한 것은 아니다.

## 검증한 baseline

실험의 Account FOR UPDATE → Book FOR UPDATE는 같은 Account의 다른 Book도 직렬화한다.
`pg_blocking_pids`로 실제 대기를 확인한 뒤 commit 순서를 제어해 삭제 우선 거절, 발행 우선
count/targets 포함, 삭제 접수 DB 오류의 전체 rollback을 확인했다. READ COMMITTED의 여러
statement가 같은 fence 아래 실행된 표본 증거이며 모든 writer의 참여를 대신하지 않는다.
[보고서](../../engineering/SCOPE_GUARD_SPIKE.md)의 conflict matrix와 미검증 목록을 함께 읽는다.

## Session·Artifact·queue 확장

[입력·queue 설계](15-input-queue-guards.md)와 [실험 보고서](../../engineering/INPUT_QUEUE_SPIKE.md)에서
Session/Artifact parent·ID 잠금 순서, Run의 불변 입력과 현재 가용성의 구분, 하위 count/target,
claim 종료 후 scope 재진입·lease CAS를 검증했다. Artifact 순서는 실제 대기·NOWAIT로 확인했다.
실제 Raw scope/sourceDeletionGeneration 매핑·전체 queue/쓰기 경로와 운영 잠금 규약은 미확정이다.
