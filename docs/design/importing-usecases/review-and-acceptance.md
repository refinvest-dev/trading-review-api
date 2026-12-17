# Import Use Case·API source 리뷰와 수용 계획

상태: source 관측·권장안·미해결 정본 차이와 **미실행** 수용 계획이다. 제품 정책/계약 변경을 채택하지 않는다.
기준 SHA는 [진입점](README.md)을 따른다. [Domain의 IMP-R/IMP-D](../importing-domain/review-and-acceptance.md)를
대체하지 않으며 아래 IUC ID는 이 Go 설계의 로컬 리뷰/계획 ID다.

## 리뷰와 확정 위치

| ID | 관측·우려 | 권장 방향·확정 위치 |
|---|---|---|
| IUC-R01 | API 설명 filename 선택 vs OpenAPI UploadArtifactMetadata.required 6개·Core 필수 검사. Domain 저장은 null | 기존 schema/consumer 영향부터 Context 정본을 통일. Go에서 선택값 완성으로 선언하지 않음 |
| IUC-R02 | Validate omitted target은 schema상 admission current, Core는 Session 생성 pin만 허용·current equality 확인 | ADR-099가 Session 생성 pin·승인 catalog exact 지원·replay 비재검사로 확정. [접수 설계](../import-validate-admission.md) |
| IUC-R03 | 명시 retry는 새 Run/old input/result pair 보존, retry/delivery policy는 현재 settings 사용 | 계산 pin과 실행 정책을 분리해 새 Run 정책 선택/감사·budget을 리뷰. 새 hard deadline 적용 없음 |
| IUC-R04 | A helper length+NUL vs Validate/Retry B length+colon, request target absent/explicit·policy resolve의 payload 차이 | operation별 byte 호환성·legacy mapping·원요청/resolve 의미와 고정 vector를 Context에서 확정. 통일 refactor 금지. Validate의 B profile·생략/명시 구분은 ADR-099가 확정(vector 미작성) |
| IUC-R05 | command 뒤 Get/publication 조회, 반환 시 상태 진전·삭제·response 유실 가능 | receipt+Query composition 우선안. commit과 응답 실패·현재 replay 의미를 internal/public 계약 리뷰로 연결 |
| IUC-R06 | Core에 quality-report 전용 route/Use Case 검색 결과 없음; Artifact mapper는 coverage/detection null 고정 | canonical 필요 surface와 source 미구현/누락을 구분. verified coverage/report mapping·새 query 상세화 필요 |
| IUC-R07 | Core Session response의 uploaded/missing roles·canValidate는 schema 미정의; quality 배열 응답 상한 미정 | 실제 Web 소비/optional·empty/null·bounded projection을 Context에서 검토. 추가 field·잘라내기·0 합성 금지 |
| IUC-R08 | multipart metadata-first/last·stream use/metadata callback, broad catch로 일부 기술/저장 이상을 REQUEST_INVALID 처리 가능 | Go의 단일 Close 소유자·취소/read bound·safe parser 오류와 UNKNOWN/cleanup 분리. 구체 helper는 실제 consumer로 확정 |
| IUC-R09 | Create/Upload/Validate는 parent lock 후 claim, 삭제는 claim/기존 request 조회가 앞섬; Get/List는 다중 SELECT | 전체 writer/control graph로 lock/unique fence·count snapshot/read strategy를 저장 상세화. 모든 경로가 안전/위반이라고 source만으로 단정하지 않음 |
| IUC-R10 | 설명의 owned 410과 일부 operation responses 누락, retry 410은 별도 required error shape | Context OpenAPI/공통 정책·internal 오류 번역부터 정리. Restore/SQL/CAS를 blanket 400/409로 매핑 금지 |
| IUC-R11 | raw-only는 보존된 Revision/Analysis 유지, Session 삭제는 종속 immutable closure. 고정 count/기존 모듈 service만으로 교차 정합성 미증명 | TradingRecord 권위+Workflow 단일 Tx·Analysis 차단/체크포인트·요청 count/완료 proof를 저장/Workflow 카드로 상세화 |
| IUC-R12 | Core 현재 writer는 참고 source이며 목표 중계/Go dispatch는 미연결 | Core TR writer 중단 후 Go 단일 쓰기·같은 DB의 TR 전용 소유권 인계. 기존 smoke/문서 CI를 Go 업무 E2E로 주장하지 않음 |

현재 Context 충돌/누락은 [ADR-076 후보 연결](../importing-contract-review.md)에 정책/대안·consumer와 함께 구체화했다.
후보는 미채택이며 기존 OpenAPI/규칙을 자동 수정한 것이 아니다.
계약 PR과 snapshot 전파·Go 구현 승인을 서로 다른 단계로 유지하며 이 문서만으로 Core/Compute/Web을 수정하지 않는다.

## source 근거

- [Create service](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt)·[Create command](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/create/CreateTradingImportSessionCommand.kt)·[public request](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/CreateTradingImportSessionRequest.kt)·[Book imports controller](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingBookImportController.kt).
- [Upload service](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/upload/UploadTradingImportArtifactService.kt)·[stream command](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/upload/UploadTradingImportArtifactCommand.kt)·[metadata](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/upload/TradingUploadMetadata.kt)·[Session controller](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionController.kt).
- [Validate](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/validate/ValidateTradingImportSessionService.kt)·[Retry](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/retry/RetryTradingImportSessionService.kt)·[Admission factory](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionFactory.kt)·[Admission Guard](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionGuard.kt).
- [Get](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/get/GetTradingImportSessionService.kt)·[List](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/list/ListTradingImportsService.kt)·[Session View](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/TradingImportSessionView.kt)·[Session response](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionResponse.kt)·[Artifact response](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/artifact/TradingSourceArtifactResponse.kt).
- [Session delete](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/delete/DeleteTradingImportSessionService.kt)·[raw delete](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/deleteartifact/DeleteTradingSourceArtifactService.kt)·[Deletion result](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/deletion/TradingDeletion.kt).
- [A fingerprint](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/support/TradingRequestChecks.kt)·[B fingerprint](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/NormalizationInputFingerprint.kt)·[멱등 adapter](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingIdempotencyStoreAdapter.kt).

quality route 부재는 위 고정 Core의 application/port/web 및 source 전체에서
`quality-report|getTradingImportQualityReport|GetTradingImportQualityReport`를 검색한 관측이다.
publication adapter의 주석을 제외한 전용 경로/Use Case가 없었다. 배포/네트워크 404 실험을 한 것은 아니다.

## 미실행 수용 계획

Given/When/Then의 세부 fixture·실제 SQL/HTTP는 구현 범위 확정 후 작성한다. 아래는 실행 결과가 아니다.
정본 [Acceptance](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md)의 stable Scenario ID/Then을 대체하지 않는다.

| 계획 ID | 조건·실행 | 기대 결과 |
|---|---|---|
| IUC-A01 | Create의 같은 key/같은 payload 동시 요청, 다른 Book/payload 재사용 | Session 하나·기존 상태 replay / payload conflict, 각 owner namespace 분리 |
| IUC-A02 | omitted/null/exact policy·client reference null/empty, current 정책 변경 후 replay | 합의된 payload 동등성·처음 pin/매핑 보존, 묵시 재접수 없음 |
| IUC-A03 | Create와 parent 삭제·archive, foreign/absent·잘못된 zone/mode | 현재 Guard/합의 policy·hidden 404, 새 claim/Session 부분 저장 없음 |
| IUC-A04 | multipart 두 순서·중복/누락/unknown part·잘린 metadata/file·취소 | 호환 순서 수용·invalid는 안전 오류, 단일 Close·bound·slot 미소비·cleanup |
| IUC-A05 | 실제 raw 크기 상한-1/상한/+1, 선언 크기/hash/type/dialect 불일치 | 실제 상한 검증·정본 413/415/422/입력 의미, 등록/로그 원문 없음 |
| IUC-A06 | same role/hash·다른 filename, size/type/dialect/key 변경 | artifact identity와 request 동등성 구분, 기존 descriptor 불변·정확한 200/409 |
| IUC-A07 | upload preflight 뒤 Validate/삭제·slot 경쟁 | final Guard/slot/멱등 Tx로 수렴, 늦은 raw 공개/고아 방치 없음 |
| IUC-A08 | Object 성공→DB 실패/UNKNOWN→disconnect/cleanup 실패 | adopted Object 보호·원래 key/fence 복구, unresolved 재조정, slot/mapping 단일성 |
| IUC-A09 | 두 role 중 하나 미등록/만료/generation 변경에서 Validate | 422 누락/410 raw·삭제 의미, RECEIVED/기존 pin 보존·Run/dispatch 없음 |
| IUC-A10 | Validate target absent/null/exact/다른 set·duplicate key·current 변경 | 채택한 version 선택/strict decode·replay 의미, 묵시 repin/default 실행 없음 |
| IUC-A11 | 같은/다른 key Validate 경쟁·VALIDATING active Run 불일치 | 정상 기존 접수 수렴·불일치 안전 충돌, Run/dispatch/mapping 부분 저장 없음 |
| IUC-A12 | retryable PROCESSING_FAILED와 다른 terminal 상태·raw TTL equality | 합의된 상태에 새 Run, 만료 410+REUPLOAD_REQUIRED, 잘못된 retry는 무변경 |
| IUC-A13 | Retry 동시 key/replay·old Run/terms/hash/result pair·정책 변경 | 새 Run 하나·retryOf, 계산 pin 불변·새 Run 정책 선택 기록, old attempt 발행 없음 |
| IUC-A14 | 접수 Tx 각 저장 실패·commit 응답 유실·브라우저 abort | atomic rollback 또는 UNKNOWN 복구, commit된 작업 유지·중복 접수 없음 |
| IUC-A15 | receipt 뒤 Get 전에 완료/삭제·query dependency 실패 | commit 사실과 현재 view/오류 분리, 201/202/replay의 합의된 응답·재접수 없음 |
| IUC-A16 | Get의 5 status·accepted report 누락·rejected null·raw-only | 정확한 nullable/필수 필드, quality/Revision 합성 금지·보존 결과 유지 |
| IUC-A17 | List 빈/마지막/overflow page·owner/parent·publication/삭제 동시 | bounded []·현재 권한·count/items snapshot 정책, Run 이력 전체/N+1 불필요 로드 방지 |
| IUC-A18 | Quality endpoint의 verified report/미완료/rejected null·다른 Session latest | exact report 또는 409 unavailable, 새 200 null·다른 report 대체 없음 |
| IUC-A19 | Artifact coverage/detection·추가 UI 필드·대형 issue 배열·원문 진단 | 채택한 DTO·실제 근거·bound 계약, 임의 잘라내기/0·원문/locator 노출 없음 |
| IUC-A20 | raw-only 삭제 중 normalization/late result·accepted raw 삭제 | raw 접근/새 grant 차단·필요 실행 무효화, Ledger/Analysis 보존·실제 부재 확인 |
| IUC-A21 | Session 삭제와 Analysis 발행/재처리·scope count 동시 변경 | 정확 closure/count/checklist·같은 Guard/Tx, 삭제 commit 뒤 stale 공개 금지 |
| IUC-A22 | Record 차단 저장 뒤 Analysis 실패·purge 부분 실패/재시작 | 접수 Tx 전체 rollback 또는 commit된 차단 유지·checkpoint 재개, proof 없이 COMPLETED 금지 |
| IUC-A23 | 삭제 same key/target·부모/child overlap·purge 뒤 replay/control | former owner 권한·기존 request/count 보존, 정상 조회와 control 분리·foreign 숨김 |
| IUC-A24 | public/Core→Go/Worker trace·서비스/actor 위조·timeout/구조화 오류 | 인증/멱등성과 trace 분리, retry 410 전용 shape·safe error, durable 수명 유지·로그 제한 |

Import canonical 연결은 특히 TR-ACC-IMPORT-ORCH-001/002/008~018/023~028,
TR-ACC-IMPORT-QUALITY-001~005 및 TR-ACC-IMPORT-INTEGRITY 묶음을 대조한다.
이 24개 로컬 계획을 canonical ID의 fixture 구현/성공으로 표시하지 않는다.
Worker 실행/byte canonical hash oracle·V2 supplement의 검증은 [기존 Domain 계획](../importing-domain/review-and-acceptance.md)과 후속 실행 카드에 연결한다.

## 다음 작업

1. [계약 후보 연결](../importing-contract-review.md)의 IC-P01~P06을 리뷰하고 내부 Import wire/profile·OpenAPI draft·정적 예제를 상세화한다.
   실제 consumer·legacy mapping·schema/정본 적용·snapshot 전파와 정책 채택은 별도다.
2. 이 9개 실제 소비자의 Reader/Store·admission/publication·멱등 mapping·Object cleanup 능력을 골라
   Tx-bound binding·SQL lock graph·unique fence/UNKNOWN·count/closure·read snapshot·ID/값 인계를 상세화한다.
3. durable dispatch/grant/poll/result/publication/ACK의 Worker C/Q·lease/counter/budget·bounded stream 실행 카드를 별도 작성한다.
4. 확정한 Domain/Use Case/API·저장/수용 범위를 리뷰한 뒤 명시적으로 구현 단계로 전환한다.

새 업무 구현/DDL·실제 DB/운영 적용·Go E2E는 이번 산출물이 아니다.
