# Analysis 통합 판정·구현 전 조건

상태: **구현 전 문서 통합 리뷰**. 제품 후보 채택·업무 구현·실제 SQL/운영 수용 완료를 뜻하지 않는다.
Go `ca1d1c8f3cce90bb315a896d2b0ce306c45770a5`, Context `d6eb79cb7b4308b21e2787c3387955476f29a78c`, Core `3eb596eda23c94ec883ade2b34f694988d364b6a`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`를 기준으로 대조했다.
[리뷰 기록](../../engineering/ANALYSIS_INTEGRATED_DESIGN_REVIEW.md)은 실제 수정과 검증 범위를 구분한다.

후속(2026-12-23): Context ADR-102가 접수·상태·목록을 채택해 AP01·05·06 가운데 그 범위는 더 이상 후보가 아니다. 접수는
[격리 구현 기록](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md)을 따른다. 아래의 AT-T01 접수 문장과 logical key
서술은 채택 전 내용이며, 다르면 ADR-102와 그 기록이 우선한다.

## 기존 결정과 이번 판정

독립 Go·동일 PostgreSQL의 Trading Review만 인계·Core TR writer 중단·Core HTTP 중계/향후 Gateway·Python 계산은 유지한다.
Module First/nested internal·Record 공개 contract·Tx-bound capability·작은 소비자 인터페이스/함수 주입·Reader/Store·
API req/res와 C/Q/Result 분리·신규 Aggregate Snowflake/legacy ID 보존도 기존 결정이다. 이번 리뷰에서 다시 선택하지 않는다.

| 표기 | 의미 |
|---|---|
| 기존 결정 | 채택된 책임/불변식을 유지. 실제 업무 구현·수용 성공과는 별개 |
| 기술 우선안 | Go 내부 구현 방향. 물리 설계·경합·source/인계 증거가 필요 |
| 제품 미채택 | Context ADR-078 AP01~06 또는 다른 DRAFT. 문서 merge/정적 CI로 채택되지 않음 |
| 증적 대기 | authority·Compute 계약·SQL·운영 데이터 등의 사실이 확인돼야 닫을 수 있음 |

계층별 원문은 [Domain](analysis-domain/README.md) → [Use Case](analysis-usecases/README.md) →
[계약 후보](analysis-contract-review.md)·[HTTP 초안](analysis-http-contract-draft.md) →
[저장/Tx](analysis-storage/README.md) → [Worker](analysis-worker/README.md) → [Port/SQL](analysis-persistence/README.md) 순서다.
이 문서는 해당 명세를 대체하거나 새 상태·해시·인터페이스 목록을 추가하지 않는다.

| ID | 통합 판정 | 상태·후속 조건 |
|---|---|---|
| AT-T01 | durable admission과 phase-aware Run·once-only input binding | 기술 우선안. AP01·V2 proof/준비 budget·저장 수용 필요 |
| AT-T02 | 하나의 Tx/잠금 graph·업무별 원자 변경 | 기존 Tx 경계 유지·물리 graph 증적 대기 |
| AT-T03 | claim epoch/row version·effect receipt/current status 분리 | 기술 우선안. lease/heartbeat 경합 검증 필요 |
| AT-T04 | DB/create/grant UNKNOWN과 유한 원격 replay 창 분리 | 기존 멱등 불변식 유지·복구/정책 증적 대기 |
| AT-T05 | immutable sealed stage와 독립 bytes/구조/hash 검증 | 기술 우선안. 실제 schema/decoder/oracle·부하 검증 필요 |
| AT-T06 | 현재 Guard 아래 coherent read·정확 selection/typed Metric | AP02~04/06 미채택·SQL/consumer 수용 대기 |
| AT-T07 | 일반 공개와 private R2/A2 최종 공개·ACK 결정 분리 | 기존 원자성 유지·private source/ADR-073 증적·정책 대기 |
| AT-T08 | 삭제 접근 권위·실제 부재·shared resource adoption | 기존 Record 권위 유지·Analytics absence/운영 증적 대기 |
| AT-T09 | 서비스/사용자 authority·Go 수명/오류·실제 인계 | 기존 계층 규칙 유지·AP05/06·환경/운영 gate 대기 |

## AT-T01 — 접수·Domain·입력 준비

Run은 bounded Aggregate다. 순수 `NewRun`/`RestoreRun`·private validate·업무 전이와 snapshot 복사를 적용한다.
Domain이 DB/Storage/registry를 호출하거나 전체 Metric/근거를 보유하지 않는다. Restore의 손상은 사용자 입력 400이 아니다.

접수 전 bounded V2 eligibility proof를 확인하고, 짧은 접수 Tx에서 Run PENDING/QUEUED·PrepareInput Dispatch·
source/config/version/policy·request/logical mapping을 함께 commit한다. Worker가 Tx 밖 두 artifact를 준비한 뒤
현재 권위/claim 아래 descriptors·inputIdentity/inputHash를 한 번에 bind한다. Compute create 전에는 완전한 binding이 필요하다.
미준비 PENDING/준비 실패 FAILED의 absent binding과 한쪽 입력·빈 hash 손상을 구분한다. public PREPARING은 추가하지 않는다.

AP01의 exact request/logical/source/VersionSet projection·publish 의도·failed logical 새 접수는 미채택이다.
SQL unique가 편해진다는 이유로 RevisionID/publish 필드를 canonical logical hash에 더하지 않는다.
같은 내용의 다른 Revision에 기존 Run을 재라벨하거나 새로운 public namespace를 만들어 충돌을 피하지 않는다.

## AT-T02 — 저장 능력·Tx·잠금

`LoadByID`는 command를 위한 Store 조회다. Reader는 불변 View, Store는 명시 저장 의도를 가진다.
일반 Update는 admission/input binding·terminal FAILED/COMPLETED·logical claim·pointer/ACK를 우회할 수 없다.
접수는 APC-P06, 입력 채택은 P07, terminal failure는 P11, 발행은 P13의 각 원자 단위다.
Domain `Fail`/`Complete` 호출만으로 관련 영속 변경이 완료되는 것은 아니다. 범용 Save/upsert·공통 BaseRepository는 도입하지 않는다.

```text
public command만 request namespace fence
 -> 검증 carrier -> Account/Book -> 필요한 Session/Artifact/NormalizationRun
 -> 현재 Guard/semantic 비교 -> 필요한 logical claim fence
 -> 대상 AnalysisRun -> Dispatch -> Stage/result/ACK/후속 자원
```

logical claim이 필요한 경로는 Run보다 먼저 잡는다. queue-only claim은 자체 Tx를 commit하고 새 parent-first Tx로 검증한다.
외부 Compute/Storage는 Tx 밖이다. normal publication의 Record pointer와 Workflow의 Record+Analysis 참여도 동일 실제 Tx를 사용한다.
참여자가 독립 commit하거나 종료 capability·foreign pool·중첩·Context service lookup·pool fallback을 사용하지 않는다.
전체 writer/FK/unique/trigger/cascade·다중 scope 순서는 실제 SQL로 검증해야 한다. namespace fence 보유는 semantic replay 승인과 다르다.

## AT-T03 — 실행 권한·진전 기록

Go claim epoch/nonce는 선점 권한, row version은 현재 저장 CAS, Compute attempt/token·grant revision·remote lease generation은 각자 다른 의미다.
renewal이 row version을 올리더라도 원 외부 작업의 정상 응답을 자동 거절하지 않는다. parent-first 완료 Tx에서 current row를 다시 읽고
원 epoch/nonce·intent와 현재 version/lease를 함께 확인한다. old Worker가 새 epoch의 권한을 얻지는 않는다.
ReleaseClaim은 자기 lease만 해제하며 UNKNOWN/send fence·phase·intent·누적 budget을 지우지 않는다.

grant 최초 effect receipt는 해당 action의 결과다. 이후 진전한 current status를 옛 PENDING/token/revision으로 되돌리지 않는다.
정상 poll·HTTP 재전송·재claim·Compute attempt를 같은 counter로 세지 않는다. 누적 예산과 필요 시 별도로 정의한 장애 streak도 구분한다.
구체 predicate·post-lock 시각·renew/finish/join은 [APC-P08~11](analysis-persistence/dispatch-and-recovery.md)의 수용 대상이다.

## AT-T04 — 세 가지 UNKNOWN·시계

DB commit UNKNOWN은 원 fence/영속 receipt·권위 DB, create UNKNOWN은 원 key/frozen request/job effect,
grant UNKNOWN은 별도 key/full body·expected revision/token/next token으로 복구한다. SELECT miss나 이번 503/422가 과거 효과의 부재 증거는 아니다.
known job 404·원격 key/receipt 보관 창 종료 뒤 새 create/key/cutoff로 자동 복구하지 않는다. 안전한 재전송을 증명할 수 없으면 unresolved로 남긴다.

Compute 초기 포함 3 attempts/Job 생성+24h cutoff는 Go 준비 deadline/Worker lease가 아니다.
요청 timeout·외부 HTTP timeout·Go lease·Compute lease·grant/payload/ACK expiry·cleanup/drain을 분리한다.
Job 생성 전 준비/503 예산·hard deadline·새 failure 의미는 미확정이다. Worker 재시작으로 원 시각/budget을 초기화하지 않는다.

## AT-T05 — 수신·Stage·검증

현재 V1은 cap 아래 단일 payload다. bounded spool/streaming은 Range/chunk/gzip 등 새 wire를 허용하지 않는다.
정확 entity bytes/media/encoding/size/SHA 뒤 strict JSON·세 typed Metric/6 section·actual counts·source closure·UTF-16/JCS oracle을 검사한다.
표준 JSON decoder/Marshal만으로 정본 strictness·canonical hash가 증명되지는 않는다. 빈 값/0/null/false/[] 의미를 보정하지 않는다.

append batch의 exact identity/fingerprint/checkpoint·Seal·같은 immutable incarnation 검증·MarkVerified를 분리한다.
mutable stage에 VALIDATED flag만 붙이거나 선언 count/hash만 믿지 않는다. 부분 DML 오류는 callback까지 전파해 rollback한다.
실제 bounded DB rows API·Close 수명은 현재 Runner 능력을 조사해 구현 시 확장하며 pool로 우회하지 않는다.

## AT-T06 — 조회·selection·Metric

Analysis가 result-bound selection/order/page를 정하고 Record는 정확 source facts/완전 근거 chain을 제공한다.
missing item skip·postfilter·total 보정·7종 role의 임의 4종 cast를 하지 않는다. distinct Unit/membership/allocation/direct total은 다르다.
classification absent는 outcome UNAVAILABLE과 다르고 typed Metric 내부 hash와 Analysis wrapper hash도 다르다.
read V2 후보는 Compute input/result/hash V2가 아니다. Review 전역 합산/가짜 0·raw 재계산으로 과거 품질을 채우지 않는다.

현재 Guard·visibility·items/total을 같은 응답 snapshot으로 읽는다. 교차 Reader shared parent 보호는 모든 관련 writer의 참여를 전제로 하며
일반 조회에 SKIP LOCKED를 사용하지 않는다. Object I/O는 Tx 밖·응답 전 현재 Guard 재확인이고 이미 발급한 URL/시작된 응답의 철회는 별도 정책이다.
AP02~04/06와 LP05의 coherent schema·consumer/legacy 수용은 여전히 미채택이다.

## AT-T07 — 공개·private pair·ACK

일반 발행은 result/Run·logical success binding·Record pointer·disposition/ACK를 같은 실제 Tx로 확정한다.
full-binding Existing만 원 성공 receipt를 복구하며 같은 hash만으로 다른 source/attempt를 성공 처리하지 않는다.
Workflow는 private R2/A2·lineage/latest pair·재처리 완료를 한 Tx로 공개한다. prepare/custody는 PERSISTED가 아니다.
실패/취소의 known abort는 R1/A1 유지, commit UNKNOWN은 원 pair/receipt로 판정한다. private source capability/FK·결정 창/TTL은 후속 조건이다.

ACK는 결정 commit 뒤 고정 body/key/disposition만 재전송한다. 발행 성공 뒤 전송 실패로 result를 재발행하지 않는다.
expiry 이전 404/409 incident와 pinned expiry 이후 ACK_RESOURCE_EXPIRED 종료를 구분한다.
local FAILED/취소 의도만으로 current payload를 stale로 ACK하지 않는다. unexpected CANCELLED/public projection도 AP05에서 닫아야 한다.

## AT-T08 — 삭제·실제 부재·공유 자원

Record Guard/Generation/Tombstone가 접근 권위다. Analysis cleanup 완료 여부가 접근 허가를 대신하지 않는다.
Raw-only는 retained Ledger/Analysis를 보존한다. immutable sourceDeletionGeneration과 현재 Raw/Book scope generation을 섞지 않는다.
삭제 request/count/checklist·Analysis 차단은 같은 parent/Tx, 후속 purge는 checkpoint 기반이다. cancel 202·TTL/lease 만료·404만으로 실제 삭제 완료를 선언하지 않는다.

shared/content-addressed artifact 정리는 adoption과 cleanup reservation을 같은 resource guard로 직렬화한다.
DB intent만으로 늦은 외부 I/O의 부재가 증명되지는 않는다. Analytics 원격 actual-absence/late-create fence는 아직 계약 gate이며
Normalization runtime 삭제 계약을 Analytics의 증거로 복사하지 않는다. 미확인 component가 있으면 전체 COMPLETED가 아니다.

## AT-T09 — authority·Go 경계·인계

Core/Gateway service 인증 AND 서명 사용자 위임·현재 Member authority·Go Account/Book 소속/Guard를 구분한다.
Analysis ingress 초안은 존재하지만 채택/운영 구현은 없다. Core Member 차단과 Go commit의 선형화·Worker authority profile도 별도 gate다.
사용자 JWT/요청 Context를 durable Worker에 저장하지 않는다. browser abort는 이미 접수된 작업 취소 Command가 아니다.

API req/res↔C/Q/Result↔Domain/View↔wire 변환과 safe error/code·trace를 각 경계가 소유한다.
raw driver/SDK 원인을 public Wrap/Join/Unwrap chain에 붙이지 않는다. 작은 interface/함수 주입·명시 module.go 조립·Aggregate 소유 typed ID를 사용하고
모든 Use Case interface·BaseAggregate/event bus·빈 패키지를 공통 형식만을 위해 생성하지 않는다.
leaf ID package는 실제 import cycle/소비 필요가 확인될 때만 검토한다.
종료는 새 claim 중단·유한 I/O/heartbeat cleanup·join→pool Close다. HTTP handler의 기존 drain 증거를 미래 Worker join 증거로 쓰지 않는다.

실제 인계에는 UUID/Snowflake·lossless JSON/금액/시간/hash·원 logical/request receipt/UNKNOWN·lineage/count/history와 backup/복구 증거가 필요하다.
Core TR 업무 writer 중단 전제를 유지하며 이중 쓰기 전환을 추가하지 않는다. Member/Strategy/Backtest·Compute 소유 테이블은 Go로 옮기지 않는다.

## 닫아야 할 조건과 다음 작업

1. Context AR-G01~06에서 AP01~06·LP05·private 결과 수명/취소·authority/실행 정책의 의미를 확정한다. Go 문서 merge는 채택이 아니다.
2. Workflow 삭제·복합 재처리 Domain 소유권/Use Case·C/Q/Result·참여 capability를 상세화하고 위 Tx/lock/control·private source 조건을 연결한다.
3. 구현 범위를 명시한 뒤 해당 기존 수용 계획을 실제 fixture/SQL/HTTP/동시성·장애 주입과 연결한다. 새 의미 없는 테스트 목록을 복제하지 않는다.
4. AR-G07/08의 runtime/consumer·최신 snapshot·DB 이력/단일 writer 인계·복구/운영 증거로 적용을 판정한다.

제품 후보의 채택이 필요한 업무 경로와 Go 내부에서 먼저 검증할 수 있는 기술 실험을 구분한다.
각 gate가 남았다는 이유로 모든 독립 기술 작업을 중단하거나, 문서 완료만으로 업무 구현을 시작하지 않는다.
