# Record/Analysis child intent·private 준비

상태: [저장 설계](README.md)의 WUC-09/10 기술 우선안. [WP04](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_REPROCESSING_IDENTITY_DRAFT.md)의
별도 child profile·지원 Compute surface·private source는 미채택/미구현이다.

## type별 실행과 지원 gate

| type/산출물 | 준비할 입력/child | 기존 구현만으로 부족한 점 |
|---|---|---|
| REPARSE_SOURCE / R2 또는 R2+A2 | 유효 raw/artifact·exact normalization target·원 provenance의 Record child | accepted Session을 재개하지 않는 child profile·create/result/grant/delete binding |
| REBUILD_LEDGER / R2 또는 R2+A2 | canonical/terms 또는 등록 migration input·Record child | Python 함수 존재는 durable canonical-input job 계약의 증거가 아님 |
| RERUN_RECONSTRUCTION / R2 또는 R2+A2 | canonical/terms·새 reconstruction manifest/ReviewUnit | raw normalization으로 우회하지 않음. exact input/result/hash와 지원 target 필요 |
| RERUN_ANALYTICS / A2 | retained published Revision·두 input artifact·config/Analytics pin | 공개 source V2/완전 proof·현재 Guard·지원 exact target 확인 |
| REEVALUATE_FINDINGS / A2 | 호환 Metric/evidence/config 또는 정본이 허용한 source | 현재 Finding disabled literal은 Finding-only 실행 지원이 아님. 자동 full rerun 금지 |

WP01 outputs를 pin한 범위만 만든다. optional config/parent Analysis의 존재를 outputs의 권위로 사용하지 않는다.
현재 strict Compute DTO에 purpose/operationKind를 임의로 추가하거나 source/hash version을 조용히 바꾸지 않는다.

## 원 child intent와 BindOnce

| 묶음 | 고정 내용·현재 확인 |
|---|---|
| parent binding | parent Run/업무 attempt·child 역할/목적·owner/Book·exact source/target·원 정책/cleanup 소유권 |
| child identity | 고정 child ID/dispatch identity·Record source Session/Revision/provenance 또는 Analysis source/result ref |
| semantic input | descriptor bytes/media/hash·normalization input 또는 Analytics 두 artifact/identity·version/config/result pair |
| remote effect | 최초 create key/frozen body·attempt/token/generation·각 grant action key/body/expected revision·최초 effect receipt |
| prepared result | exact descriptor·sealed stage incarnation·독립 verification·immutable input/source/result hash·제한 수명 |

child ID/intent를 먼저 durable 저장하고 지원된 외부 호출을 수행한다. 한 parent/업무 attempt/역할의 같은 intent는 full-binding Existing으로 수렴한다.
이미 고정한 child/input/result pair를 다른 content로 바꾸거나 restart마다 새 Run/dispatch/key를 만들지 않는다.
입력 준비는 Tx 밖 bounded read/export/spool, 채택은 짧은 현재 Guard/claim Tx에서 전체 descriptor/hash 묶음을 한 번에 고정한다.
한 artifact/빈 hash를 준비 완료로 저장하지 않는다. content-addressed 공유 자원은 adoption/cleanup reservation을 같은 resource guard로 검증한다.

## ordinary Import와의 분리

ordinary NormalizationRun의 Session 소속 모델·독립 실행 상태·불변식은 유지한다. ReprocessingRun의 child intent는
ordinary Run 상태를 임의 수정하는 통로가 아니다. 지원 child 실행 모델/저장 namespace는 WP04/WF-G02에서 검토하며
새 독립 Aggregate나 Workflow 상태 정본을 추가했다고 해석하지 않는다.

원 ImportSession ACCEPTED/createdRevision·ordinary active head는 유지한다. Session을 VALIDATING으로 되돌리거나
ordinary validate/publish에 skipValidation/includePrivate bool을 주어 child를 통과시키지 않는다.
현재 Core V3 active-session unique는 ordinary persistence 제약이다. Compute가 같은 unique를 갖는다는 의미가 아니다.
child namespace/관계·active uniqueness·parent logical active와 FK를 실제 물리 설계에서 정한다. 제약 삭제·가짜 Session 복제로 우회하지 않는다.
원 provenance가 여러 source를 가질 경우 단일 importSessionId로 축약하지 않고 source deletion closure에 연결한다.

## private R2 → A2

1. Record가 exact R2/stage를 Seal→독립 검증→MarkVerified하고 purpose-bound PreparedRevisionReceipt를 저장한다. 일반 공개는 아니다.
2. R2의 stable ID·V2 supplement/manifest·input hash에 쓰이는 immutable fields를 고정한다. 최종 공개 때 ID/내용을 다시 발급/수정하지 않는다.
3. Workflow는 Record 공개 prepared-source capability로 parent/attempt/목적·현재 scope·정확 incarnation/receipt를 검증한다.
4. Record는 bounded exact source read/export/grant만 제공하고 Analysis가 자기 두 입력·AnalysisInputIdentity/inputHash를 BindOnce한다.
5. A2 Compute/검증 stage·PreparedAnalysisReceipt를 Analysis가 소유한다. Record/Analysis 준비는 독립 짧은 Tx이며 final publication까지 비공개다.

public Reader에 includeStaging flag를 붙이지 않는다. caller가 만든 ref/struct는 권한 proof가 아니다.
grant 발급/재발급도 parent/child 목적·현재 Guard·같은 source identity·TTL을 확인한다. raw TTL을 연장하지 않는다.
Raw-only의 retained Revision 분석과 raw-dependent reparse는 다른 scope다. immutable sourceDeletionGeneration과 현재 Raw/Book 세대를 혼용하지 않는다.
R2의 준비 완료만으로 원 reparse의 lifecycle/삭제 검사를 생략하지 않으며 정확 단계별 무효화 의미는 child profile과 함께 검증한다.

private source가 public Revision FK 대상이 아직 없다고 R2를 조기 공개하거나 ID를 임시→최종으로 재매핑하지 않는다.
stable namespace/typed mixed ID·실제 FK·ordinal/publication stamp와 입력 hash 필드·stage 승격 비용은 WF-G03/LP 조건이다.
public visibility를 바꾸는 metadata 방식이 가능한지 조사하되 대량 이동/최종 제약 검사의 비용을 해결했다고 주장하지 않는다.

## lease·phase·receipt를 구분한다

| 권한 | 검증/소유 |
|---|---|
| parent orchestration claim | parent의 due 단계/전환·최종 decision을 조율하는 epoch/nonce·lease |
| child execution claim | 각 모듈의 input/create/poll/stage checkpoint 실행 권한·별도 epoch/version |
| prepared receipt | 완료된 정확 child/attempt·불변 stage/source/hash의 모듈 영속 증거. lease가 아님 |

child가 자기 현재 claim과 parent의 **업무 attempt/취소·Guard**를 확인해 준비할 수 있는 조건을 정의한다.
parent Worker의 임시 lease가 바뀌었다는 이유만으로 같은 업무 attempt의 정상 child를 새 계산으로 만들지 않는다.
반대로 parent가 terminal/차단된 뒤 old child Worker가 private 준비를 새 공개 권한으로 쓰지 못한다.
final Tx는 parent current claim/decision과 child의 현재 binding·유효 prepared receipt를 검증한다.
준비가 완료되어 해제된 child lease를 다시 살아 있게 요구하지 않는다. 미완료 child의 active claim과 immutable prepared receipt를 혼동하지 않는다.
renewal의 row version과 claim epoch·Compute attempt/token·grant revision·parent 업무 attempt도 분리한다.

## bounded 결과와 phase checkpoint

정확 descriptor/transport bytes·size/media/SHA를 먼저 검증한 뒤 strict schema·section/count/reference·정본 hash를 확인한다.
AppendBatch의 ordered content/fingerprint·items/checkpoint는 한 Tx, Seal은 append 종료이고 검증 성공과 다르다.
같은 immutable incarnation을 검증한 receipt만 MarkVerified한다. 부분 결과·VALIDATED flag·producer count 선언만으로 통과하지 않는다.
Record/Analysis가 필요한 불변 준비 ref를 저장한 뒤 parent가 fresh claim으로 다음 phase를 진행한다. stage bytes/전체 Domain graph를 parent에 복제하지 않는다.
각 phase ref·due·실행 정책/원 시각은 재시작으로 초기화하지 않는다. 구체 단계 enum/메서드와 SQL은 후속 소비자 Port에서 좁힌다.
