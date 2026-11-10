# ImportSession과 SourceArtifact 카드

상태: **구현 전 검토안**. [소유권/Go 규칙](README.md), [Run](normalization-run.md), [수정 후보/검증](review-and-acceptance.md).
정본 [Acceptance §3.1/§3.5](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md#3-state-transition-contract)와
[Lifecycle](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_DATA_LIFECYCLE.md)이 source와 이 설계보다 우선한다.

## Session 필드의 의미

| 묶음 | 생성/보존 기준 | 변경 경계 |
|---|---|---|
| identity·관계 | Session ID·owner·Book ID·createdAt. 현재 부모의 owner/product/mode를 Application에서 확인 | retry/삭제가 identity를 재발급하지 않음 |
| 선언 입력 | source/review timezone 원문·declared position mode·정확한 VersionSet/상품 입력 | validation admission 뒤 계산 입력 교체 금지 |
| 데이터 정책 | dataPolicyVersion·retentionPolicy·maskingPolicyVersion·evidenceRetention·deletionPolicyVersion | 당시 정책 보존, 신규 policy를 Restore/retry에 묵시 적용하지 않음 |
| 상태·동시성 | RECEIVED/VALIDATING/ACCEPTED/REJECTED/PROCESSING_FAILED·generation·deletion 차단·version | 허용 전이 + 현재 Guard/expected version·overflow 검사 |
| 실행·결과 참조 | active Run·validation 시작·생성 Revision·terminal failure·acceptedAt/rejectedAt/rawExpiredAt | 현재 실행 binding에 맞게 전이. 임의 SetRun/SetStatus/SetRevision 금지 |
| artifact slot | 두 role의 metadata/retention 상태 | RECEIVED에서 검증된 등록, validation 이후 교체 불가 |

Core create는 Book의 ACTIVE/mode와 timezone·versionSetJson 비공백을 검사한다. 이것은 현재 Account/Book 삭제 Guard나
등록된 버전의 실행 가능성을 증명하지 않는다. Go는 거대한 부모 객체를 보관하지 않고 필요한 순수 부모 범위 값으로
생성하는 우선안을 둔다. 최초 preflight 뒤 commit 직전 부모/current scope를 같은 Tx에서 다시 확인한다.
Session reviewTimezone이 Book 값과 항상 같아야 한다는 새 규칙은 만들지 않는다. Core도 생성 인자를 별도로 받는다.

## Session 전이와 결과

| 현재/사건 | 판정·결과 |
|---|---|
| RECEIVED + 검증된 첫/둘째 업로드 | RECEIVED 유지, 해당 role 등록. 두 파일이 모여도 자동 실행하지 않음 |
| RECEIVED + 같은 role/hash replay | 기존 artifact 반환. filename은 identity가 아님. slot/영속 object 중복 생성 없음 |
| RECEIVED + 점유 role의 다른 내용 | 기존 slot 불변·정본 conflict. 해당 Session의 교체가 아닌 새 Session 경로 |
| 명시 Validate + 정확한 두 ACTIVE/raw-available role | VALIDATING·새 Run/Dispatch/admission 멱등 기록을 원자 저장 |
| VALIDATING + 입력 교체/추가 업로드 | 상태/입력 불변·conflict |
| VALIDATING + 자동 재시도 | VALIDATING 유지, Run/attempt/감사에 실패와 대기 기록 |
| 운영 예산 소진/무결성 실패 | PROCESSING_FAILED, Revision 없음. retryable/userAction은 safe taxonomy에 따름 |
| 결정적 source/지원 정책 위반 | REJECTED, Revision/latest 변경 없음. 미계산 qualitySummary는 null이며 0/빈 결과를 합성하지 않음 |
| 결과 독립 검증과 최종 publication commit | ACCEPTED와 Revision/manifest/membership·Book pointer·Run PUBLISHED를 원자 반영 |
| PROCESSING_FAILED + 허용된 명시 Retry | 현재 raw/Guard/pin 확인 뒤 새 Run을 retryOf로 연결. 이전 terminal Run은 보존 |
| ACCEPTED/REJECTED + 동일 validate/retry replay | 정본 terminal NO_OP/replay; 새 재검증은 새 Session. 다른 payload는 conflict |
| raw-only 삭제 | 해당 raw 접근/재파싱·의존 실행 차단. validating이면 PROCESSING_FAILED, 이미 공개된 Ledger/Analysis 보존 |
| Session/상위 scope 삭제 | tombstone/current generation으로 정상 접근/새 접수/늦은 공개 차단, workflow/checklist로 purge |

준비 전 validation command의 거절을 Session REJECTED로 저장하지 않는다. 실패 분류는 Go가 CSV를 다시 파싱해
추정하지 않고 Compute의 승인된 safe 결과와 독립 검증으로 정한다. 원본/근거·상품 계산은 Compute 책임이다.
반환한 Domain candidate만으로 외부 성공을 응답하지 않는다. publication의 외부 성공은 commit이 확정된 뒤다.

## Artifact 필드·raw descriptor

| 값 | 검증/보존 기준 |
|---|---|
| ID/session/role | 유효 identity·해당 Root 소속·ID/role 중복 불가. 두 role slot 상한 |
| raw SHA-256·byteSize | 원본 bytes의 lowercase 64 hex·양의 실제 크기. client 주장/암호문 hash와 독립 비교 |
| media/dialect candidate | 공개 allowlist와 role에 맞는 candidate. 실제 탐지·coverage는 Compute 결과에서 확인 |
| filename | 정본상 선택 metadata. 보관 시 raw lifecycle만, identity/path/log/audit에 사용하지 않으며 purge 시 제거 |
| raw reference/key metadata | 불투명 object reference·encrypted DEK/keyVersion의 일관된 조합. SDK/평문 key는 Domain에 없음 |
| uploadedAt/rawExpiresAt/status | 현재 policy의 절대 시각·상태. 늦은 job/재기동/새 config로 TTL을 연장하지 않음 |
| deletedAt/failure/version | 허용 상태·선택 값 조합, 저장 이력/실패 보존. descriptor null만으로 실제 부재를 증명하지 않음 |

공개 업로드 상한은 현재 artifact당 50 MiB, file part는 text/csv 또는 application/vnd.ms-excel이다.
이는 [공개 upload 계약](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_API.md#22-확정된-upload-계약)의 값이다.
Run의 결과 수신 maxAcceptedPayloadBytes는 별도 pin/운영 설정이며 같은 상수로 합치지 않는다.

## 수명 시계와 raw 사용 가능성

| phase | 현재 TRADING_RETENTION_V1 anchor | gate |
|---|---|---|
| RECEIVED/VALIDATING/PROCESSING_FAILED | artifact별 uploadedAt + PT24H | now < rawExpiresAt에서만 raw 이용/재파싱. 등호부터 불가 |
| ACCEPTED | acceptedAt + P7D | 만료 전 정상 acceptance에서 적용하는 terminal 정책 anchor |
| REJECTED | rejectedAt + PT24H | source rejection의 terminal anchor |
| explicit raw 삭제 | TTL 전에도 접근/의존 실행 차단 | 물리 purge는 별도 진행·검증 |

정상 terminal 전이에서 정본 anchor를 적용하는 것과 retry/새 정책으로 임의 연장하는 것을 구분한다.
이미 expired/deleting raw를 acceptance로 되살리지 않는다. 각 artifact의 deadline이 다르면 둘 모두 사용 가능한지 확인한다.
Session/Artifact metadata 보존 기간·raw TTL·Compute terminal TTL·grant expiry는 같은 시계가 아니다.

rawReparseAvailable은 ACTIVE·now < rawExpiresAt·필요 descriptor의 구조적 존재가 기본이다.
현재 Scope Guard/소유권/실제 Storage 접근 성공은 Application/adapter가 추가 판정한다. DELETED/retained evidence를
새 raw처럼 복원하거나 SourceEvidenceSnapshot으로 재파싱하지 않는다. canUpload 같은 메모리 bool도 삭제 권한의 대체가 아니다.

Artifact 전이는 ACTIVE→RETENTION_SCHEDULED→DELETION_PENDING→DELETED, explicit delete는 ACTIVE→DELETION_PENDING,
부분 실패/소진은 DELETION_FAILED, 승인 remediation은 실제 부재 확인 뒤 DELETED다. 상태를 ACTIVE로 되돌리지 않는다.
Domain은 status/descriptor/deletedAt의 조합을 검증할 뿐 Object/DEK 부재를 확인할 수 없다. Application/adapter의
실제 부재 관측을 artifact/scope/generation·현재 lease/expected version에 결속해 저장해야 한다.

## 업로드의 DB 밖/안 경계

1. 인증·owner/current scope preflight와 크기/형식 제한을 적용하고 protected temporary storage로 bounded stream을 받는다.
2. 실제 raw bytes hash/size·암호화 write/verification을 완료한다. client metadata만으로 slot을 등록하지 않는다.
3. 짧은 Tx에서 현재 부모/Session/role/Guard·멱등성 조건을 재확인하고 metadata/slot을 commit한다.
4. 실패/replay/rollback/commit UNKNOWN의 object/reference를 구분해 cleanup한다. DB miss만으로 object 삭제나 rollback을 단정하지 않는다.

Core upload는 promotion을 DB Tx 전에 하고 replay/실패 object를 정리한다. Go에서도 임시 object와 committed
artifact를 분리해 orphan/실패 cleanup을 추적해야 한다. DB rollback이 Object rollback을 뜻하지 않는다.
단지 두 raw가 있다는 이유로 NormalizationRun/Revision을 생성하지 않으며 source raw bytes를 Root에 적재하지 않는다.
