# Import 통합 결정·잔여 조건 리뷰

**Create 한정 후속 결정:** [ADR-084 Create 정책](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)이 Create pin·A/replay·scalar 100·ACTIVE parent·Tx 보장만 채택했다. 아래 source/미채택 표기의 나머지 IC-P02/03·Validate/Retry/Upload/HTTP·실제 구현/운영 수용은 유지한다. [현재 연결](../../engineering/IMPORT_CREATION_POLICY_REVIEW.md)을 따른다.

상태: **구현 전 통합 리뷰**. 제품 정본 채택·물리 schema/SQL·운영 검증·업무 코드 완료가 아니다.
기준: Go `dd3cf9867597e644256d0cd37e4f4bfdca03775b`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`.
[리뷰 기록](../../engineering/IMPORT_INTEGRATED_DESIGN_REVIEW.md)에서 변경 범위와 실제 검사/미실행을 확인한다.

## 판정과 읽기 순서

기존 확정은 독립 Go·동일 PostgreSQL의 TR만 인계·Core TR writer 중단·Core HTTP 중계/향후 Gateway·
Python Compute 계산·Module First/nested internal·Tx-bound capability·작은 consumer Port·신규 Aggregate Snowflake/
legacy ID 보존·Reader/Store·C/Q/Result와 API req/res 책임 분리다. 이번 리뷰에서 재승인 대상으로 만들지 않는다.

| 표기 | 의미 |
|---|---|
| 기존 확정 유지 | 채택된 경계/정본을 유지. 실제 새 업무 구현/검증 완료와는 별개 |
| 기술 우선안 | Go 내부의 구체 구현 방향 후보. 소비자/물리 계약·경합/인계 증거가 필요 |
| 증적 대기 | 특정 source/환경·protocol의 사실 없이는 안전성을 확정할 수 없음 |
| 제품 미채택 | Context DRAFT 정책·wire/profile. merge/schema/CI로 채택되지 않음 |

상세 카드는 [Domain](importing-domain/README.md) → [Use Case/API](importing-usecases/README.md) →
[Context 후보](importing-contract-review.md)·[HTTP](importing-http-contract-draft.md) → [저장 경계](importing-storage/README.md) →
[Worker](normalization-worker/README.md) → [P01~P14](importing-persistence/README.md) 순으로 읽는다.
이 문서는 중복 명세가 아니라 그 사이의 판정표다. 기존 IMP/IUC/IC/IST/NWR/IPC ID와 수용 계획을 유지한다.

## 기술 우선안과 수용 조건

| ID | 판정/우선안 | 완료에 필요한 증거 |
|---|---|---|
| IT-T01 request·scope 잠금 | 기술 우선안: public request fence → Root-independent Account control carrier → Account→Book→Session→Artifact→Run→Dispatch→Stage/후속 row | 모든 command/control/Worker·암묵 FK/unique 잠금 graph·same key/different parent 경합 |
| IT-T02 stage 검증 | 기술 우선안: RECEIVING→SealStage→고정 내용 검증→MarkVerified→Publish | exact descriptor/incarnation·seal 뒤 append 차단·현재 claim·schema/제약·legacy 인계 |
| IT-T03 삭제 증거 | scope-bound Guard/proof 유지, scalar ACK mapping은 증적 대기 | 원 source scope와 삭제 scope 연결·세대 전파/ACK predicate·raw-only 보존·전체 writer |
| IT-T04 UNKNOWN | 기술 우선안: DB commit·Compute create·grant update 각각 원 identity/영속 의도·권위 proof로 복구 | 보호된 재현 자료·fence/lease·same key replay·복구 owner/기한·legacy/운영 경로 |
| IT-T05 저장 receipt | 기존 분리 유지·typed receipt/error 우선. CAS 0/부분 DML은 rollback, receipt는 commit 전 provisional | P01~P14 실제 consumer/binding·fault injection·Published/Existing full binding |
| IT-T06 Query | exact createdRevision/provenance·bounded single snapshot projection 우선 | empty/초과 page total·null/quality·data Guard·저장 손상 분류·계획/부하 |
| IT-T07 counter/clock | 기존 pin/의미 유지·단계별 typed claim/clock 매핑 우선 | post-lock 시각·due/expiry equality·기존 count/Attempt 시각 인계·retry 산술 |
| IT-T08 자원/종료 | bounded stream/spool·Close/join·durable cleanup·ACK 단독 재전송 유지 | quota/동시성·active workspace 보호·실제 부재·drain/재시작·safe 관측 |

## IT-T01 — 공통 잠금 우선안 정합화

앞선 Account/Book T01의 scope 뒤 key claim과 Import IPC의 key-first가 충돌했다.
**이번 통합 우선안은 public key가 필요한 mutation에서 namespace fence를 carrier/parent보다 먼저 확보**하는 것이다.
이전 scope 뒤 신규 claim 제안은 이 순서로 대체한다. Core 관측·이전 표본 테스트는 그대로 과거 source 증거이며
새 순서/새 carrier를 검증한 것으로 바꾸지 않는다.

```text
service/위임/operation 검증 + 비잠금 preflight
    -> 같은 business Tx의 public request namespace fence (해당 command만)
    -> 검증된 Account control carrier (기존 scope)
    -> Account -> Book -> Session -> Artifact 안정 ID -> Run -> Dispatch -> Stage/후속 row
    -> 현재 owner/Guard·payload/semantic identity 확인 -> 업무 저장·같은 claim Complete -> COMMIT
```

preflight는 최종 권한/차단 검증이 아니며 fence row를 얻었다고 접근 권한이 생기지 않는다. 원격 authority 검증은 Tx 밖이며
Member 차단과 write commit의 선형화가 해결됐다고 하지 않는다. 불일치면 claim을 포함한 business Tx가 rollback한다.
public claim을 앞선 별도 Tx에서 독립 commit해 예약하지 않는다. key 없는 Worker는 carrier/parent부터 진입하고 나중에
public namespace fence를 얻지 않는다. namespace가 여러 개 필요한 실제 작업은 전체 집합/안정 정렬을 먼저 정의한다.
**fence 확보와 semantic claim 판정은 다르다.** AcquireFence는 직렬화만 하고 fingerprint conflict·replay·신규 접수를
응답으로 확정하지 않는다. 현재 operation의 Guard/control 권한을 확인한 뒤 CompareClaim으로 payload/replay를 판정한다.
source Claim API가 insert/lock/비교를 한 번에 수행한다고 그 API를 Guard 앞으로 그대로 이동시키지 않는다.
기존 row 잠금/동일 business Tx의 미commit reservation 등 물리 fence 표현은 전체 unique/FK graph와 함께 검증한다.

새 Account는 기존 carrier가 없으므로 request fence 뒤 새 Account/carrier/mapping을 한 Tx로 초기화한다.
이 예외로 임의 기존 Account의 carrier를 lazy upsert하거나 누락을 허용하지 않는다. root-independent carrier의 실제 저장 위치·
수명/legacy 준비·retirement는 [T02](account-book-storage/control-and-overlap.md#t02-공통-control-anchor-우선안)의 증적 대기다.
Root purge 뒤에도 cleanup/remediation이 같은 잠금 identity로 직렬화돼야 한다.

queue-only claim/ACK claim은 짧은 Tx를 commit한 뒤 업무/control Tx에서 재검증한다. grant issue/consume·retention finish·
삭제 control·Analysis/Workflow가 무엇을 변경하는지 분류해 graph에 넣는다. 자기 row만 바꾸는 예외를 모든 cleanup의 우회로 쓰지 않는다.
read-only committed replay/status는 owner-filtered control 조회이며 신규 claim·carrier mutation을 하지 않는다.
일반 정상 Query의 현재 data Guard와 Root-independent 삭제 control 접근을 구분한다.

safe 오류는 adapter에서 Port 의미로 변환한다. `%w`는 안전한 내부 원인에만 사용하고 raw driver/SDK를
public sentinel과 Join/Wrap해 모듈 경계로 넘기지 않는다. UNKNOWN/cleanup/취소의 분류는 보존하되 SQL·토큰·원문은
[24번 오류 규약](../architecture/24-error-contracts.md)의 제한된 진단 경계 밖으로 전달하지 않는다.

## IT-T02 — Seal은 검증 완료 flag와 다름

seal은 **정확한 내용 집합의 변경을 닫는 단계**이며 검증 성공이 아니다. descriptor/내용 incarnation과 상태를 고정한 뒤
여러 statement/batch로 순회해도 그 내용이 불변이어야 한다. MarkVerified는 같은 incarnation/digest·현재 claim으로 CAS한다.
새 claim은 sealed data의 소유 작업을 재개할 수 있지만 append 권한을 자동 부활시키지 않는다. rebuild는 새 incarnation이며
이전 검증 proof/iterator가 새 내용으로 발행하지 못해야 한다.
source V5의 RECEIVING/VALIDATED만으로 이 규약을 충족한다고 하지 않는다. 새 상태/column/table 중 물리 표현을 선택·검증하고
legacy VALIDATED의 proof/format을 확인한다. 이름이 같다는 이유로 trusted seal로 backfill하지 않는다.

## IT-T03/04 — 서로 다른 권위와 UNKNOWN

Run source generation은 불변 입력 pin이고, 현재 Raw/Session/Book/Account 삭제 generation은 각 scope의 권위다.
서로 다른 counter의 GREATEST·숫자 대소만으로 해당 source scope의 삭제 증가가 증명되지 않는다.
scope-bound proof를 기존 normalization ACK scalar에 투영하는 조건은 정본/writer·Compute predicate와 대조해야 한다.
미확정 projection은 임의 숫자로 채우지 않으며 old attempt/무결성 실패를 DISCARDED_STALE로 ACK하지 않는다.
Raw-only 뒤 보존 Revision/Analysis와 새 분석의 정당한 입력은 data lifecycle Guard로 다룬다.

DB commit UNKNOWN은 원 key/unique fence·영속 row/outbox로 복구하고, remote create UNKNOWN은 원 create key/최초 token/body·
Compute receipt로 복구한다. grant update UNKNOWN은 별도 key/exact body/expected-next token·revision의 receipt로 복구한다.
DB intent commit이 불명확한 상태에서 외부 send부터 새로 실행하지 않는다. intent가 확정됐어도 remote 미접수의 증거는 아니다.
원 재현 자료 없는 legacy는 hold/운영 복구이며 current config·새 credential/token으로 원 요청을 추정하지 않는다.
Core V10 pause/epoch/evidence의 DBA 경로와 자동 runtime resolver는 별도 능력이다. 민감 요청 재현 자료는 제한된 암호화 runtime 영역에 둔다.

## 제품 후보와 환경 조건

| 기존 ID | 현재 진전 | 남은 조건 |
|---|---|---|
| IC-P01 filename | optional nullable 내부 draft·나머지 metadata 필수 정적화 | active public required/Core parser·실제 multipart/Unicode/보관·consumer 수용 |
| IC-P02 version | 생성 exact pin·Validate 동일 값 확인 후보 | active 설명/registry·새 Run 정책 선택/legacy·정본 채택 |
| IC-P03 replay | A/B legacy codec·원 policy resolve·현재 Guard/replay 구분 | byte oracle/SQL fence·이전 mapping·same key/different parent·채택 |
| IC-P04 response | role/canValidate·verified report/coverage·상태별 null 초안 | 실제 projection/consumer·큰 quality 상한·근거 없는 0/coverage 금지 |
| IC-P05 receipt/error | 접수 receipt+현재 Query·Retry 410·error/status draft | public/internal mapper·post-commit 실패/fast terminal·trace/메시지 수용 |
| IC-P06 ingress | 내부 9 operation·별도 audience/exact scope 정적 draft 작성 | issuer/authority Import profile 확장·키/route registry·쓰기 차단 선형화 |
| IT-E01 DB/ID 인계 | 기존 ID/hash/history 보존 방향·TR만 인계 | 실제 target/history/catalog/backup·carrier/stage/intents·ID node/seed/restore·최소 권한 |
| IT-E02 runtime | Core TR 중단/Go 단일 writer·기존 main smoke/기술 CI | 실제 Go 업무 binding·SQL/경합/성능·Storage/Compute/권위 E2E·운영 리허설 |

이 표는 Context [ADR-076 후보](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_IMPORT_CONTRACT_DRAFT.md)·
[내부 HTTP 초안](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_IMPORT_HTTP_DRAFT.md)의 **미채택** 상태를 유지한다.
모든 제품 후보를 Go 문서에서 채택하거나 외부 시스템 권한을 가정하지 않는다.
명시 Retry의 새 Run 정책 선택과 같은 Run 내부 pin 불변을 구분하고, ADR-071 hard deadline·새 public cancel·새 ACK disposition은 도입하지 않는다.

## 다음 작업

Import의 Domain/Use Case/API/저장/Worker/Port 상세 카드와 통합 판정표는 작성했다. 위 증적 대기는 업무 구현 전 필요한 조건이며
독립적인 다음 Domain 설계까지 막지 않는다. 다음은 **LedgerRevision·Manifest·Evidence·Membership/ReviewUnit·조회/발행 공개 계약**을
상세화하는 범위다. [Ledger 카드](ledger-domain/README.md)에 Domain·모듈 공개 경계를 작성했고 10개 source 리뷰와
LGR-A01~16 미실행 계획을 연결했다. 다음은 Ledger의 operation별 조회/발행 Use Case·C/Q/Result·API 매핑과 source/정본 차이 검토이며
그 뒤 Analysis·교차 Workflow로 이어간다. 기존 미실행 계획과 새 경계의 검증을 구분한다.
