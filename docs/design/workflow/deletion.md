# 삭제 접수·실제 부재·복구

상태: [상세 설계 검토안](README.md). 기존 lifecycle을 보존하며 T02/T03·Context 삭제 control DRAFT의 추가 권장안은 계속 미채택이다.
원 [control/overlap 검토](../account-book-storage/control-and-overlap.md)와 [Analysis APC-P15](../analysis-persistence/stage-publication-and-lifecycle.md)를 연결한다.

## scope와 현재 권위

| target | 차단/정리 대상 | 보존·경계 |
|---|---|---|
| SourceArtifact raw-only | 해당 raw/filename/DEK·임시 copy·그 raw를 쓰는 normalization/reparse 실행과 grant | artifact 최소 metadata/hash·snapshot·기존 Ledger/Analysis. Book 전체 세대 무효화 금지 |
| ImportSession | raw/artifact/snapshot·그 provenance가 기여한 records·이를 포함한 전체 Revision/derived results | 같은 Book의 완전히 독립된 session/revision만 유지. Revision membership 일부 수정 금지 |
| Book | 모든 session/ledger/analysis/reprocessing·private stage·입출력 copy/keys/runtime와 Book | Account/다른 Book 유지 |
| Account | 모든 Book subtree와 Account | Member/다른 Account 유지 |
| Member | 해당 Member의 TR 전체·진행 중 작업 | Core Member 삭제 조율에 참여. Go가 Member table이나 다른 bounded context를 삭제하지 않음 |

Session 영향 closure는 단일 import_session_id FK 조회로 끝나지 않는다. provenance 병합/descendant가 해당 source를 포함하면
전체 Revision과 derived result를 제거하고, unaffected latest 선택 또는 null은 해당 primary purge Tx에서 함께 바꾼다.
Analysis가 selection을 만들 때 쓰던 public 조회 필터를 cleanup inventory에 복사하지 않는다.

Guard는 `(scope 종류, identity, generation)`에 결속한다. immutable sourceDeletionGeneration과 현재 삭제 scope 세대는 다르다.
서로 다른 scope 숫자의 max를 내부 권위로 사용하지 않는다. 기존 Compute/ACK scalar·hash projection은 보존하고 따로 검증한다.
Record 차단 commit 직후 정상 read/admission/publication/grant는 거절하며 Analysis 정리 완료를 기다려 접근을 허용하지 않는다.
이미 시작한 response/발급 URL의 철회 보장은 별도 계약·실측 조건이다.

## 요청 Tx와 세 가지 기록

1. service/서명 actor·현재 authority를 검증한다. public 신규 command는 owner+기존 operationId+key namespace fence를 먼저 잡는다.
2. 검증된 immutable parent 관계로 공통 carrier→Account→Book→필요 Session/Artifact를 확보하고 현재 소유권·scope/세대를 확인한다.
3. Guard 뒤 semantic replay/conflict를 판정한다. 동일 committed deletion replay는 아래 별도 read 경로다.
4. 같은 fence에서 요청 시점 membership/count·복구 가능한 cleanup 범위·필수 checklist를 고정한다.
5. Record의 차단/세대/Tombstone·DeletionRequest/원 mapping·Record 실행 차단과 Analysis의 영향 실행/정리 intent를 **같은 실제 Tx**에 저장한다.
6. commit 뒤 202 접수 Result를 반환한다. Compute/Storage 취소/삭제·authority HTTP는 callback 밖이다.

| 기록 | 정확한 의미 | 갱신 경계 |
|---|---|---|
| 일곱 affected count/provenance | accounts/books/importSessions/artifacts/ledgerRevisions/analysisRuns/reprocessingRuns의 요청 시점 논리 수 | replay/retry/remediation에서 불변. NormalizationRun은 AnalysisRun count가 아님 |
| 논리 cleanup closure | 정확 owner/parent·영향 Revision/Run·private stage·기존 child cleanup 관계 | count와 같은 fence에서 복구 근거 보존. 모든 거래 row의 메모리 적재 불필요 |
| 구체 workset/checkpoint | 원 논리 대상의 object/Run/attempt/dispatch/resource incarnation·실제 확인 결과 | 늦게 알게 된 job ID 등은 원 identity에 결속해 보완. count 증가/새 정상 admission 아님 |

상태를 DELETION_PENDING으로 바꾼 뒤 ACTIVE-only로 집계해 자기 대상을 누락하지 않는다. published-only 필터·
staging chunk 수 합산·child의 과거 count 합산도 금지한다. private Revision/Run의 논리 identity를 중복 없이 세는
상태별 membership은 후속 물리 설계에서 명시한다. 이 문서만으로 새 count 정책을 채택하지 않는다.
LEGACY_PARTIAL·snapshotStatus 부재는 과거 부분 집계다. 현재 row를 세어 REQUEST_TIME_SNAPSHOT으로 backfill하지 않는다.

count만 고정하고 locator capture를 무조건 뒤로 미루면 다른 purge가 근거를 없앨 수 있다. 우선안은 같은 Tx에서
bounded DB 집계/manifest·참조 보존으로 closure를 복구할 수 있게 하는 것이다. 상세 capture 지연은 그 보존 증명이 있을 때만 검토한다.
Analysis count/intent 실패·mapping 충돌을 포함한 어느 단계든 오류면 전체 rollback한다. 기본 0·빈 계획은 absence proof가 아니다.
같은 owner/scope/generation의 중복 request는 DB uniqueness로 막는다. 다른 key 접수의 기존 request/410 응답 의미는
Context와 대조하며 새 key 때문에 세대를 다시 올리거나 기존 FAILED를 재시작하지 않는다.

## 실행과 component별 부재 증거

Worker는 queue-only Tx에서 자기 lease만 claim하고 commit한다. 새 parent-first Tx에서 control/plan을 확인하고 작업을 배정한 뒤
Tx 밖에서 외부 I/O, 다시 짧은 Tx에서 exact receipt/current claim·post-lock 시각·row version·scope generation으로 checkpoint한다.
queue lock을 가진 채 parent를 기다리거나 plan/finish에서 다른 request lease를 사용하지 않는다.

| component | 완료에 필요한 사실 | 충분하지 않은 것 |
|---|---|---|
| PRIMARY_DATA | 고정 closure의 모듈 소유 DB row·read index·private stage 제거/참조 정리, pointer 일관성 | 요청 count=0·batch DELETE affected rows만 확인 |
| DERIVED_RESULTS | 영향 Analysis/result/evidence·관련 artifact·unpublished child의 실제 정리와 의존 closure | public Run 상태/일부 descriptor 삭제 |
| RAW_OBJECTS / RAW_KEYS | exact owner/locator/incarnation의 live object 부재·DEK/접근 key 제거 | delete HTTP 접수·DB locator NULL만 기록 |
| TEMPORARY_COPIES | spool/input export/staging/workspace·orphan과 진행 중 write의 정지/부재 | 파일 목록 한 번 비어 있음·DB cleanup intent |
| COMPUTE_RUNTIME | 유효한 feature 계약으로 job/attempt/grant/payload·실행 자원 종료·late-create fence 확인 | cancel 202/CANCELLED·lease/TTL 만료·404·ACK 204 |

Raw-only에는 retained ledger/analysis용 PRIMARY_DATA/DERIVED_RESULTS 삭제를 적용하지 않는다. 임시 copy도
raw를 포함한 사본과 retained canonical/analysis input을 구분한다. 해당 scope에 없다는 NOT_APPLICABLE은
고정 checklist/검증된 coverage의 의미여야 하며 구현되지 않은 모듈을 건너뛰는 표시가 아니다.

Normalization은 현재 `PUT /trading-review/normalization-runs/{coreNormalizationRunId}/deletion`을 사용한다.
job ID 없는 create UNKNOWN도 원 Run/Session/source generation으로 fence하고, request ID/삭제 scope generation과
반환 identity 전체를 검증한다. PENDING은 정상 대기이며 dependency failure counter를 올리지 않는다.
ABSENT는 해당 실행 자원의 종료/join·부모 payload 해제·job/grant/runtime 사본 부재까지의 계약이다.
**Analytics에는 동등한 remote fence/actual-absence 계약이 아직 없다.** Normalization ABSENT DTO를 이름만 바꿔 받거나
Analytics cancel/cleanup source를 근거로 전체 COMPUTE_RUNTIME 완료를 찍지 않는다. 필요 component가 미확인이면 전체 COMPLETED 금지다.

Go 사본도 write intent→resource reservation·새 채택 차단→Tx 밖 purge/부재 확인→완료 CAS가 필요하다.
shared/content-addressed 자원은 adoption과 같은 resource guard/incarnation으로 직렬화한다. refcount=0만 보고 삭제하지 않는다.
늦은 외부 write/UNKNOWN·재시작 orphan이 남으면 완료할 수 없다. 다른 owner는 같은 hash여도 별도 object/DEK/scope다.

## Root 이후 control·중첩 요청

| 경로 | 검증/권한 |
|---|---|
| committed DELETE replay·status | 현재 인증/operation 권한·owner-filtered mapping/request. Root ACTIVE/존재 불필요, 새 claim/세대 없음 |
| 정상 Query·새 admission | 현재 owner/parent·scope Guard·정당한 visibility. 삭제 request는 접근 허가가 아님 |
| purge/checkpoint/remediation | 원 owner/target/불변 parent·scope generation·원본/계획·현재 lease/version·동일 공통 fence. Root ACTIVE 불필요 |

mutation에는 Root가 없어도 공유 잠금 identity가 필요하다. 기존 T02의 **Account 범위 control carrier 우선안**을 재사용 검토한다.
provenance와 실제 conflict fence는 다르며 request row 하나의 lock만으로 parent/child가 직렬화되지 않는다.
carrier는 Record의 최소 관계/잠금 저장이며 새 Aggregate나 상태 정본 복제가 아니다. 신규 Account와 원자 초기화·legacy 준비·
FK/Member 삭제·retirement/비용은 미검증이다. client parent로 lazy upsert하거나 missing 관계를 추론하지 않는다.

parent는 자신의 요청 시점 count를 보존하고 기존 child/remediation의 정확 coverage를 의존한다. pending Book row는 한 번,
이미 purge된 Book은 live count 0이어도 남은 object/runtime coverage는 포함한다. Session 0개 Book도 관계가 식별돼야 한다.
child FAILED는 원 이력 유지·새 remediation으로 해결하며 parent 세대를 child에 덮지 않는다. child는 parent ACTIVE/완료를 기다리지 않는다.
서로 다른 request의 proof 공유는 정확 owner/scope/generation·resource/component 범위를 검증하는 후속 protocol 조건이다.

## 실패·재시작·완료

완료 항목은 재생성하지 않고 미완료 항목만 재시도한다. dependency 오류는 versioned bounded backoff/예산, 정상 PENDING은 별도다.
claim 횟수·poll 횟수·HTTP retry와 업무 실패 횟수를 혼합하지 않는다. 기존 live purge 24h SLA는 재시작/parent 대기로 연장하지 않는다.
예산/SLA 소진은 FAILED와 안전한 partial failure·경보, 접근 차단 유지다. 구체 Go counter/수치는 Worker 설계에서 source/정책과 대조한다.

외부 삭제 성공 뒤 checkpoint 응답 유실은 같은 item/locator로 재확인한다. DB commit UNKNOWN이면 원 request/lease/receipt의
효과를 권위 fence로 해소하기 전 실패/완료·새 remediation을 확정하지 않는다. stale 응답은 checkpoint/capacity/pointer를 변경하지 않는다.
shutdown은 새 claim 중단→유한 I/O/heartbeat 정리→join→pool Close이며 브라우저 abort는 삭제 취소가 아니다.

모든 live component가 실제 absent일 때만 COMPLETED다. backup은 별도 due·rolling 최대 30일·deletion ledger 180일을 따른다.
restore는 quarantine→ledger replay/denylist·key revocation→삭제 scope 검증 후 traffic을 연다. backup 만료를 live purge 증거로 쓰지 않는다.
carrier/locator는 진행/복구에 필요한 수명과 기존 보관 정책을 함께 만족해야 한다. unresolved 실행을 만료시켜 absent로 만들지 않는다.
