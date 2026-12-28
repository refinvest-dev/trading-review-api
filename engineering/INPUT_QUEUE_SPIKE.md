# Session·Artifact·queue Guard 확장 실험

검증일: 2026-11-07. [모듈·Guard 실험](SCOPE_GUARD_SPIKE.md)의 후속으로 G02의 일부 범위를
확장했다. 실제 제품 API/Worker·정규화 계산·migration·공개 계약 구현이 아니다.
context ADR-072와 승인된 계약을 유지하며 ADR-073은 계속 초안이다.

## 확장한 구조

기존 [modulebound fixture](../experiments/transactions/modulebound/README.md)에 Record 소유의
Importing/Dispatch/Execution/Inventory capability를 추가했다. module.go가 같은 Tx scope로
자기 Application과 Store를 조립한다. Analysis/Workflow의 기존 공개 경계는 유지한다.

- Importing: 표본 Session 생성, 입력 검증·Run/Dispatch/active-run 원자 접수, grant metadata,
  Artifact 가용성 표식·Session 무효화.
- Dispatch: queue row만 SKIP LOCKED로 claim. claim Tx를 끝낸 뒤 업무 Tx에 재진입한다.
- Execution: Run의 저장 입력과 ticket identity를 먼저 대조하고 현재 Guard/입력/lease를 재검증.
- Inventory: 삭제 권한 아래 하위 Session/Artifact/Run/Dispatch의 count와 target을 고정.

fixture의 PENDING/COMPLETED는 테스트 실행 표식이다. 정본 ImportSession/NormalizationRun 상태
전이를 구현하지 않는다. Session의 active-run CAS·Run의 독립 실행 상태가 같은 Tx에서 바뀌는
점을 검증하며, ACCEPTED Session을 되돌리는 재처리 모델을 도입하지 않는다.

## 잠금과 generation

업무 Tx의 보수적 순서는 Account → Book → Session → Artifact(ID 오름차순) → Run → Dispatch다.
Artifact를 잠그는 private 순서는 caller의 입력 배열을 수정하지 않는다. Account 배타 잠금으로
같은 Account의 다른 Book도 직렬화된다. 처리량 최적화는 검증하지 않았다.

입력은 값 타입 배열로 복사되고 Run row에 고정된다. 현재 Artifact의 deleted/generation/TTL과
Session/Book 상태는 따로 읽는다. Raw 삭제는 현재 Artifact만 바꾸고 기존 Revision/Analysis와
다른 Session을 보존한다. immutable Run 입력을 현재 generation으로 고쳐 쓰지 않는다.

**fixture의 artifact별 pin 두 개는 정본 scalar `sourceDeletionGeneration`의 wire/SQL 표현을
제안한 것이 아니다.** 정본의 불변 source identity와 현재 삭제 scope generation을 구분하는
검증만 수행했다. role/hash/VersionSet·raw scope의 최종 매핑은 기존 정본과 실제 schema로 확정해야 한다.
Go JSON은 표본 metadata 저장일 뿐 canonical hash bytes나 새 API schema가 아니다.

## queue claim과 lease

claim은 Dispatch row만 잡고 owner/attempt/DB-clock expiry를 저장한다. Run 입력 조회는 immutable
metadata read이며 여기서 Run/Account 잠금을 추가하지 않는다. 그 Tx를 commit한 뒤 새 업무 Tx가
scope부터 잠그고, 결과 저장 직전 lease owner·attempt·expiry를 CAS한다.

ticket의 scope를 그대로 믿고 잠그지 않는다. 저장된 Run 입력을 먼저 읽어 ticket과 비교하고,
scope 확보 뒤 Run을 잠가 다시 대조한다. session active-run도 확인한다. 만료 lease, 같은 owner의
과거 attempt, 다른 owner로 재선점된 attempt는 결과·실행 상태를 변경하지 못한다.

실제 Compute 제출 전 승인과 terminal 발행 전 재검증은 둘 다 필요하다. 이번 fixture는 외부
Compute를 호출하지 않고 **결과 반영 단계**를 검사한다. claim 성공을 Compute 제출 권한이나
삭제 완료로 해석하지 않는다. claim 뒤 잘못된 scope를 막기 위해 Guard를 SKIP LOCKED로 읽지 않는다.

## 실제 실행 결과

환경: Go 1.27.3/pgx v5.12.0, Windows amd64 일반 실행, 로컬 PostgreSQL 17.
`TRADING_REVIEW_REQUIRE_DB=1`, `CGO_ENABLED=0`으로 다음을 실행했다.

```text
gofmt -w 변경 Go 파일
go vet ./...
go test -count=1 -timeout=3m -json ./...
```

최종 실행 결과 **64 pass event(부모 6개 포함), 말단 검사 58개, test skip/fail 0개**다.
기존 43개와 새 21개를 포함하며 DB 없는 architecture 검사도 합계에 포함한다.

최초 전체 실행은 기존 explicit-scope 성공 경로 한 곳의 Windows TCP connect에서
`invalid pointer address` 오류로 실패했다. 새 modulebound package는 통과했다. driver/test의
자동 재시도나 skip을 추가하지 않고 같은 조건으로 전체 명령을 다시 실행해 통과를 확인했다.
동일 코드의 재실행은 60개 통과였고, generation-only 검사를 보강한 최종 실행도 통과했다.
정확한 최초 연결 오류 원인은 미확정이며 최초 실패 로그와 최종 실행 로그를 로컬에 구분해 남겼다.
과거 Windows race loader 실패와 이번 일반 실행도 구분한다. Linux race는 실제 PR CI로 확인한다.

| 시나리오 | 검증 결과 |
|---|---|
| dispatch 저장 DB 오류 | Run·Session active-run·Dispatch 모두 rollback |
| 같은 Session의 추가 active Run | 기존 active Run 유지, 신규 접수 거절 |
| 잘못된 Session/Artifact parent | 현재 scope 안에서 거절, Run 없음 |
| 역순 Artifact 입력 | 실제 blocking PID·두 번째 row NOWAIT로 ID 잠금 순서 확인, 저장 입력 순서는 보존 |
| Raw 삭제·반복 삭제 | 현재 Artifact generation 한 번 증가, Book generation/기존 Run pin/Revision/Analysis 유지 |
| Raw 삭제 후 grant·늦은 완료 | 거절, 다른 Session의 완료는 허용 |
| TTL 지난 Artifact | admission/grant 거절, 새 Run/grant 없음 |
| Session 무효화 후 claimed 완료 | 거절, 기존 Run 입력 generation 유지 |
| 삭제 먼저 → 신규 Session 생성 | 실제 대기 후 차단, 기존 count/targets 유지 |
| 생성 먼저 → 삭제 | 실제 대기 후 commit된 Session과 두 Artifact 포함 |
| 다른 worker의 SKIP LOCKED claim | 잠긴 Dispatch를 건너뛰고 다른 Run만 선점 |
| claim 보유 → 삭제 대기 → claim commit → 업무 Tx 재진입 | 실제 두 대기 관계 확인, 순환 대기 없이 진행·삭제 뒤 완료 거절 |
| 만료 lease | 재선점 전에도 결과 저장 거절 |
| 같은/다른 owner의 새 attempt | 과거 attempt 거절, 현재 attempt만 1회 저장 |
| 차단/삭제/TTL 변화 없이 현재 Book/Session/Artifact generation만 변경 | 기존 ticket 거절, 현재 값을 ticket에 대입해도 immutable pin 대조에서 거절 |
| ticket scope/pin 위조 | immutable Run 입력 대조에서 거절 |
| 하위 inventory 저장 DB 오류 | parent 차단/generation·양 모듈 checklist·하위 count/targets 모두 rollback |
| Book 삭제 뒤 grant·claimed 완료 | 거절, 하위 inventory 고정 |

generation-only 변경은 각 검사 조건을 독립적으로 확인하는 DB fault 주입이며 제품 복원/재활성화
명령을 제안하지 않는다. 테스트 전용 expiry 이동은 fixture row에 DB 시각 기준 과거 값을 넣으며 실제 lease 만료 시간을
기다리지 않는다. 경합 순서는 channel·backend PID·pg_blocking_pids/NOWAIT로 확인한다.
전체 DB 초기화 없이 loopback `refinvest_integration`의 실행별 임시 schema만 생성·제거했다.

## 판단과 남은 범위

claim Tx와 업무 Tx를 분리하면 scope→queue 경로와 충돌하는 claim이 queue를 먼저 내려놓고
scope에 재진입할 수 있음을 표본에서 확인했다. 이 결과를 모든 ACK/purge queue의 lock inversion
해결이나 모든 deadlock의 부재로 확대하지 않는다.

G02의 Session/Artifact/queue 표본을 추가했지만 다음은 남아 있다.

- 실제 catalog/index·전체 write/grant 경로·Account/Member cascade·정본 일곱 count/provenance.
- 실제 Raw scope와 scalar sourceDeletionGeneration 매핑·실제 role/hash/VersionSet·상태 전이.
- lease renewal·취소·remediation·outbox/ACK/purge queue별 충돌·대용량 대상의 bounded capture.
- Compute 제출/취소/ABSENT, signed URL 철회·Object/DEK·외부 물리 purge와 COMPLETED 증거.
- 실제 네트워크 응답 유실·rollback 실패·deadlock/serialization retry와 production Tx 선택 ADR(G01).
- 서비스/사용자 위임 인증, 정확한 내부 API, migration baseline·서비스 E2E(G05/G06 등).

fixture의 30초 lease·1시간 가용성은 테스트 설정이며 운영 budget 결정이 아니다. grant는 metadata만
기록한다. 늦은 결과의 ACK disposition·retention 복구는 구현하지 않았다. 이미 공개한 결과의
재조회/ACK만 재전송하는 protocol도 이 fixture의 중복 완료 거절로 대체하지 않는다.

## 근거

- [Go Worker/입력 경계 설계](../docs/architecture/15-input-queue-guards.md)
- context [Persistence](../../../context/docs/trading-review/TRADING_REVIEW_PERSISTENCE.md),
  [Runtime deletion](../../../context/docs/trading-review/compute-protocol/TRADING_RUNTIME_DELETION.md).
- [PostgreSQL 17 SELECT/SKIP LOCKED](https://www.postgresql.org/docs/17/sql-select.html),
  [explicit locking](https://www.postgresql.org/docs/17/explicit-locking.html),
  [isolation](https://www.postgresql.org/docs/17/transaction-iso.html).
