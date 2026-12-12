# Root 이후 control·overlap·remediation

상태: [저장 설계](README.md)의 기술/제품 후보 대조. 기존 terminal 실패/새 remediation 규약은 유지하고
Account carrier·overlap coverage의 추가 의미는 [control DRAFT](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REVIEW_DELETION_CONTROL_REVIEW_DRAFT.md)·
[T02/T03](../account-book-storage/control-and-overlap.md)의 물리 우선안/증적 대기로 구분한다.
Account와 하위 Book의 제품 의미는 [ADR-096 적용 설계](account-admission-and-coverage.md)를 우선한다.

## 세 가지 접근 경로

| 경로 | 권위/필요 관계 | 수행하지 않는 것 |
|---|---|---|
| 원 owner의 committed replay/status | 현재 인증/operation·owner-filtered 원 mapping/request·정확 요청 의미 | Root ACTIVE 요구·새 generation/lease/실행 권한 생성 |
| 정상 resource 조회/새 admission | 현재 owner/parent·Record Guard·visibility·권한 | 삭제 request 존재로 접근 허용 |
| purge/checkpoint/remediation | 승인 control actor·원 request/owner/불변 parent·scope-generation·보존 plan·현재 lease/version·공통 conflict fence | client parent 신뢰·pool fallback·없는 관계 추론 |

Root 이후에도 겹치는 모든 mutation이 같은 잠금 identity를 사용해야 한다. 우선안은 Record 소유 최소 Account control carrier다.
carriers는 새 Aggregate/업무 상태 복제본이 아니며 provenance와 conflict fence는 각각 필요하다.
Account 생성과 원자 초기화·legacy 준비·Session 0개 Book 관계·Member 삭제/다중 carrier·retirement/FK 비용을 검증해야 한다.
누락 carrier를 임의 lazy upsert하지 않는다. 읽기 전용 status에 불필요한 parent를 강제하지 않지만 mutation에 필요한 관계 부재는 복구 대상이다.
실제 기존 row 재사용과 별도 최소 row/advisory 대안은 T02 범위다. 이 문서가 물리 table/algorithm 채택을 완료하지 않는다.

## parent·child 요청의 독립성과 coverage

parent 차단은 자기 접수 commit에서 적용한다. child의 원 count·scope-generation·requestedAt·FAILED/완료 이력을 덮지 않는다.
parent count는 자기 시점의 논리 membership이며 기존 child의 과거 count를 더하지 않는다.
Book row가 이미 없어도 child object/runtime/key/copy 정리가 남았다면 parent closure에는 해당 관계/잔여 coverage가 필요하다.
Session 0개 Book도 control/보존 parent 관계로 식별해야 하며 Session task만으로 모든 descendant를 찾았다고 하지 않는다.

| 단계 | 원자/검증 조건 |
|---|---|
| dependency 연결 | 공통 parent fence에서 원 owner/ancestor 관계·정확 child request/remediation chain·필요 component/resource 범위를 기록 |
| child 자체 진행 | 자기 claim/control·원 generation·plan으로만 checkpoint. parent ACTIVE/완료를 기다리지 않음 |
| parent coverage 평가 | child의 검증된 exact resource/incarnation·source/scope proof·component 범위로 자기 closure의 포함 관계를 판정 |
| 실패/불명확 | unresolved dependency로 유지·원 SLA/budget에 따라 실패/경보. child 자동 재개/전체 성공 처리 금지 |

의존 방향은 parent→기존 child/remediation coverage다. 서로가 상대 terminal을 기다리는 순환을 만들지 않는다.
같은 물리 자원에 대한 idempotent delete와 서로 다른 request의 완료 CAS는 다르다. 다른 request lease로 item을 완료하지 않는다.
proof 공유/인수는 별도 검증된 receipt protocol이 필요하다. 검증 없이 parent 성공/child COMPLETED·checkpoint 개수만 복사하지 않는다.
parent와 child의 숫자 generation은 scope identity가 다르면 대소로 비교하지 않는다.

## WUC-04 — 새 remediation의 원자 경계

1. 운영 actor/복구 근거·정확 FAILED request와 같은 owner/scope-generation·원 parent/coverage를 확인한다. client operator flag는 권한이 아니다.
2. 신규 ID는 업무 Tx 밖에서 준비한다. 공통 carrier/필요 parent를 확보하고 원본/기존 remediation을 안정 순서로 확인한다.
3. 동일 remediation 의도의 기존 receipt가 있으면 full binding을 대조한다. 동시 생성의 single-successor 관계를 검토한다.
4. 새 DeletionRequest·remediationOf·원 count/provenance/checklist origin·잔여 workset·검증된 item 증거의 연결·모듈 intent를 같은 Tx로 저장한다.
5. 원 FAILED/state/count/감사 이력을 보존한다. 새 request는 자기 version/claim/실행 수명을 가지며 외부 작업은 commit 이후다.

기존 proof 재사용은 원 resource incarnation·absence coverage·재생성 차단이 여전히 성립할 때만 가능하다.
원 요청의 payload-free 관계를 잃었거나 legacy_coverage_unknown이면 빈 새 계획으로 성공시키지 않는다.
새 requestedAt을 가지는 attempt와 원 snapshot의 기준 요청/시각을 구분한다. 원 count를 새 시점 REQUEST_TIME_SNAPSHOT으로 재표기하지 않는다.
원 SLA 위반 이력은 새 attempt로 지워지지 않는다. remediation의 실행 budget/새 deadline 정책은 명시 검토하고
새 requestedAt/backup due를 이용해 기존 backup snapshot의 최대 보관 기간을 연장하지 않는다.

현재 [Core V14](https://github.com/refinvest-dev/core-api/blob/3eb596eda23c94ec883ade2b34f694988d364b6a/tradingreview/adapter/persistence/src/main/resources/db/migration/V14__trading_deletion_execution_leases.sql)는
원본 owner+target의 partial unique와 remediation_of unique를 사용한다. 정본의 owner+scope+generation identity와 같은 제약이 아니다.
모든 request에 같은 owner/scope/generation unique를 걸면 새 remediation을 막을 수 있다. 원본 멱등성·실행 attempt·chain/직접 successor
각 identity를 구분하고 exact schema/legacy inventory·FK·retention과 함께 후속 Port/SQL에서 검증한다.
원본 하나에 직·간접 remediation을 어떻게 연결할지와 terminal remediation의 후속 복구를 문서 없는 새 public retry 정책으로 만들지 않는다.
새 운영 endpoint/인증 scope·body schema를 여기서 추가하지 않는다.

## shared resource·late I/O

| 경계 | 보존 조건 |
|---|---|
| adoption | exact owner/resource incarnation·현재 유효 scope·다른 Run/retained 결과 참조를 같은 resource guard에서 확인 |
| cleanup reservation | 고정 deletion intent·새 adoption/write 차단·참조 coverage를 원자 확보. refcount=0만으로 삭제 허가 없음 |
| Tx 밖 purge | 고정 locator/incarnation·지원 backend의 삭제/부재 확인·진행 write 종료/fence |
| finish | 원 reservation/effect·현재 claim/control·actual proof로 checkpoint. stale 응답이 새 incarnation을 완료하지 않음 |

DB reservation만으로 이미 진행 중인 외부 write가 종료되지는 않는다. 늦은 write·create UNKNOWN·crash orphan이 살아 있으면 absent가 아니다.
Object backend의 version/조건부 삭제·retained input 참조·workspace 실행 소유자 종료 증거가 필요하다. 미확인이면 gate로 유지한다.
다른 owner의 같은 hash는 별도 object/DEK/scope다. Revision-wide Artifact purge를 한 Run cleanup에 무조건 사용하지 않는다.

## 수명·restore·실제 인계

live 완료와 backup 만료는 다르다. 정본의 primary/object/runtime 24h, backup snapshot 최대 30일,
완료/복구 후 삭제 ledger 180일과 실패 복구 전 만료 금지 규칙을 유지한다.
control carrier·원 mapping·관계/receipt는 필요한 재개/restore 수명과 개인정보 보관 정책을 함께 만족해야 한다.
최소 payload-free 감사와 민감 locator/키 자료의 수명을 분리하고 불필요한 locator/금융 payload를 180일 무조건 보관하지 않는다.
expiry로 unresolved component를 없애거나 원 scope를 새 generation으로 부활시키지 않는다.

restore는 quarantine→삭제 ledger replay/denylist·key 철회→scope 재생성 방지 확인→traffic 순서다.
backup 보관 정책 존재는 restore 검증 완료가 아니다. receipt/remote fence 보관 창·legacy Run 재생성 위험도 검증해야 한다.
Go 인계 시 Core TR writer 중단·원 ID/hash/mapping/count/checklist/UNKNOWN·원본/remediation·workset/checkpoint·DB 이력/backup 복구를 조사한다.
미기록 migration 재실행·자동 baseline/repair·UUID→Snowflake 변환은 하지 않는다.
