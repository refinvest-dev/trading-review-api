# 삭제 접수·count·복구 가능한 inventory

상태: [저장 설계](README.md)의 기술 우선안. 제품 의미는 Context [Lifecycle](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_DATA_LIFECYCLE.md)·
[Persistence](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_PERSISTENCE.md), 추가 overlap/control 의미는 미채택
[control DRAFT](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md)를 따른다.

## WUC-01의 세 경계

| 경계 | 수행 | 수행하지 않는 것 |
|---|---|---|
| preflight | strict command·현재 service/서명 위임/authority·bounded owner/target 관계·known receipt/pin 복구·신규 ID 준비 | receipt 존재만으로 최종 semantic replay/새 mutation 권한 판정 |
| 짧은 Workflow Tx | 같은 Scope의 Record/Analysis 참여·request fence/현재 Guard·inventory 고정·차단/generation/tombstone·요청/intent/mapping | Compute cancel/delete·Object I/O·원격 authority 조회 |
| commit 이후 | 현재 권한 아래 접수 receipt/View 응답·Worker의 durable 단계 재개 | 응답 유실/browser abort를 접수 rollback/삭제 취소로 해석 |

command의 operation/target path와 기존 public namespace를 보존한다. 임의 client scope enum이나 body owner를 권한으로 받지 않는다.
Member cascade는 승인된 Core orchestration 참여다. 새로운 public Member target/schema를 Go에서 만들거나 Member 테이블을 삭제하지 않는다.
서비스 간 Member 차단과 commit 선형화·cascade의 다중 Account/빈 Member coverage는 WF-G07/08의 별도 gate다.

## 하나의 접수 Tx

1. 원 namespace fence를 선점하고 검증된 carrier/parent 집합을 공통 순서로 확보한다. fence는 semantic 승인과 다르다.
2. 현재 owner/scope Guard를 확인한 뒤 원 payload/receipt를 비교한다. 신규와 committed replay/control 경로를 구분한다.
3. 신규 대상의 논리 membership·count/provenance·고정 checklist와 원 closure를 복구할 근거를 같은 fence에서 확보한다.
4. Record의 접근 차단·해당 scope 세대/tombstone·DeletionRequest와 Analysis의 **영향 범위만** 차단/cleanup intent를 저장한다.
5. 원 public mapping/접수 receipt·후속 실행의 durable 참조를 함께 저장한다. 요청만 Insert하고 실행 근거를 다른 Tx에서 처음 만들지 않는다.
6. 어느 참여 단계라도 실패하면 callback error로 전체 rollback한다. 원 request/generation/count가 부분적으로 남으면 안 된다.

count를 차단 전 읽든 차단 후 읽든 **논리 membership 정의가 같아야** 한다. DELETION_PENDING 변경 후 ACTIVE-only 집계는 금지한다.
READ COMMITTED에서 여러 statement를 사용한다면 모든 membership 변경 writer가 같은 parent fence에 참여한다는 전제가 필요하다.
한 SQL의 snapshot만으로 다른 시점 Analysis 조회/closure도 고정됐다고 주장하지 않는다. 물리 aggregate/manifest 방식과 Tx 비용은 미검증이다.

## count·closure·workset을 나눈다

| 기록 | 필수 의미 | 보완 가능성과 금지 |
|---|---|---|
| affected count | accounts/books/importSessions/artifacts/ledgerRevisions/analysisRuns/reprocessingRuns의 요청 시점 논리 수·snapshot provenance | 불변. purge된 row 수·child 과거 count·현재 0으로 재계산하지 않음 |
| logical closure | exact owner/parent·provenance/descendant·영향 Revision/Run·기존 child 정리 관계·capture coverage | 접수 시 원 범위 고정. 상세 workset을 복구할 보존 참조/manifest 필요 |
| execution workset | 원 대상의 Run/attempt/dispatch·object/key/copy/incarnation·모듈 checkpoint와 검증 상태 | 원 intent의 늦은 job ID 등만 근거 있게 보완. 새 정상 admission·원 count 증가가 아님 |

Raw-only는 해당 artifact count와 raw/그 입력 의존 실행을 다루고 기존 Ledger/Analysis를 보존한다.
Session 삭제는 단일 import_session_id FK를 넘는 provenance/descendant closure를 사용한다. Revision membership을 일부 수정해 남기지 않는다.
Analysis와 Reprocessing의 0은 각 소유 모듈의 정확 inventory/coverage가 증명할 때만 가능하다. 미구현 모듈을 0으로 처리하지 않는다.
NormalizationRun은 Session 소속 실행이며 analysisRuns에 합산하지 않는다. private Run/Revision은 논리 identity별 한 번이며
public visibility/stage chunk 수로 count하지 않는다. private 상태별 count membership은 Context/물리 모델 대조 gate로 남긴다.
요청당 일곱 count는 서로 다른 종류다. 합계로 object 수나 실제 absence를 판단하지 않는다.

## bounded capture의 최소 조건

- 접수 시 DB 집계와 immutable source/control 관계·resource ref를 보존한다. 전체 거래 rows를 Go heap에 올리지 않는다.
- 대량 상세 capture를 후속 page로 나누려면 원 membership 범위와 참조가 다른 purge/TTL보다 오래 보존돼야 한다.
- closure ref에는 원 scope/generation·정의 의미·확인된 coverage와 capture 진행/완료를 결속한다. 단순 captured=true/빈 목록만으로 완전성을 증명하지 않는다.
- chunk/page checkpoint는 저장한 항목·원 page identity/진행 ref와 같은 Tx로 반영한다. 중간 실패를 다음 offset으로 건너뛰지 않는다.
- locator/key의 payload-free 관계를 삭제 전에 보존한다. 새 상세를 찾을 수 없는 legacy는 UNKNOWN coverage·복구 대상으로 남긴다.

이 조건을 충족할 물리 표현이 없으면 상세 capture를 미룰 수 없다. 긴 count/closure Tx를 짧다고 선언하거나
자동으로 여러 Tx로 쪼개 snapshot 의미를 바꾸지 않는다. fan-out/잠금 시간·실행 계획은 실제 DB 수용 대상이다.

## replay·중복·WUC-02

committed same-key DELETE replay는 현재 인증/operation 권한과 owner-filtered mapping/request로 원 접수 사실을 읽는다.
Root ACTIVE/존재·새 claim/세대 증가를 요구하지 않는다. 새 key로 이미 삭제 중인 scope를 요청할 때 기존 request/410의 정확 의미는
현재 계약과 대조하며 임의 자동 merge·두 번째 generation 증가로 해결하지 않는다.
mapping NULL/불완전·SELECT miss는 이전 rollback 증거가 아니다. 원 namespace/fence와 권위 상태로 복구한다.

DeletionReader는 요청/원 count/checklist·component checkpoint·safe failure/시각·backup due의 일관된 불변 View를 반환한다.
Root를 join해 이미 purge된 요청을 누락하거나 status GET에서 claim/repair/purge를 실행하지 않는다.
상세 locator/DEK/토큰·lease nonce를 response/log에 노출하지 않는다. owned request status와 정상 resource owner 410/foreign 404는 다른 경계다.
Core Member가 삭제/차단된 뒤의 사용자 접근과 운영 control 권한은 ingress/authority 정책으로 검증하며 owner ID 보유만으로 허용하지 않는다.
LEGACY_PARTIAL/부재 provenance는 그대로 보존한다. schema의 기본 0을 REQUEST_TIME_SNAPSHOT으로 승격하지 않는다.
