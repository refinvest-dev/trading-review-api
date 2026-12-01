# Import 내부 HTTP draft와 Go 적용 경계

생성 POST는 [ADR-091 검증](../../engineering/IMPORT_CREATE_HTTP_VERIFICATION.md), 단건 GET은 [ADR-092 검증](../../engineering/IMPORT_SESSION_GET_VERIFICATION.md)을 따른다. 아래 내용은 나머지 Import 작업 설계의 배경이 되는 초기 계약 후보와 당시 상태를 기록한다.
Context [내부 HTTP 설명](https://github.com/refinvest-dev/context/blob/abcf671b1dba5a356e78490e462be21146203740/docs/TRADING_REVIEW_IMPORT_HTTP_DRAFT.md)·
[9개 operation OpenAPI](https://github.com/refinvest-dev/context/blob/abcf671b1dba5a356e78490e462be21146203740/openapi/drafts/trading-review-import.yaml)·
[정적 checker](https://github.com/refinvest-dev/context/blob/abcf671b1dba5a356e78490e462be21146203740/scripts/verify-trading-review-import-draft.py)를 먼저 읽는다.
[기존 계약 후보 연결](importing-contract-review.md), [Use Case/API](importing-usecases/README.md),
[Domain](importing-domain/README.md)의 정본/현재 사실/권장안 구분을 유지한다.

## 새 계약 후보의 범위

Core→Go의 Import create/list/get/upload/validate/retry/quality·raw-only/Session 삭제 9개 operation이다.
public namespace·기존 성공 DTO/status·원본/결과 version/hash/ACK·TR 데이터 소유권은 유지한다.
내부 audience는 import:v1, route별 scope는 read/create/upload/admit/delete의 단일 exact string 후보다.
service credential AND 서명된 사용자 위임·caller/route registry·현재 authority/owner/Guard를 검증해야 한다.
typed ID/Actor struct나 incoming header의 존재를 인증 증명으로 쓰지 않는다.

삭제 polling은 기존 ADR-075 공통 deletion control GET·account-book profile의 별도 위임을 재사용한다.
Core가 opaque request ID로 공통 route를 호출하고 Go가 request owner를 검증한다.
Import 토큰을 자동 승격하거나 Root ACTIVE를 control 조회에 강제하지 않는다.
여러 draft가 연결됐다는 사실은 issuer/권한/배포 구현이 완료됐다는 뜻이 아니다.

**기존 Member authority wire는 owner-query/read만 수용한다.** Import audience/scope-pair·원 위임/hash/check/actor/시간
결속을 후속 authority 계약에서 확장/검증하기 전 기존 read proof를 Import/쓰기 근거로 재사용하지 않는다.
위임 미지원·불일치/장애는 fail closed이며 resource lookup/claim/쓰기를 진행하지 않는다.
Member 차단 snapshot과 쓰기 commit 사이의 선형화도 미확정이다. DB 안의 authority RPC/두 번 확인으로 해결됐다고 하지 않는다.
runtime은 계속 비활성이며 static x-extension은 이 조건의 문서 표기다.

## 계층·타입·자원 수명

| 경계 | 적용 방향 |
|---|---|
| Core/Gateway 중계 | Cookie/CSRF 종료·내부용 header 제거/재구성, 원 Idempotency-Key·허용 media/trace 전달. Compute key를 Go credential로 재사용하지 않음 |
| Go inbound HTTP | req/res·strict decode·body/path/query/header·service/위임 검증 경로와 safe error mapper. Application 구체 service 직접 import 금지 |
| Use Case | Command/Query→Result/error. 요청 취소/trace ctx 첫 인자, 업무/Tx 의존성은 명시 주입. 작은 consumer interface/함수만 생성 |
| Domain | Session 소속 Artifact/Run·순수 불변식·입력/결과 pin. transport JSON/map·HTTP/SQL·stream 미포함 |
| Reader/Store·Tx | Query projection과 command용 Load 분리, 같은 실제 Tx의 bound capability·현재 Guard/owner·멱등/unique fence. Context Tx lookup 재도입 없음 |
| Storage/Compute | 외부 I/O는 Tx 밖. bounded stream·원 bytes 검증·durable dispatch/lease/checkpoint·결과 발행/ACK를 분리 |

Create/Validate/Retry의 최소 receipt와 현재 Query를 합성해 full public Session DTO를 반환하는 방향이다.
이미 terminal이 된 현재 응답도 201/202 의미를 유지하며 post-commit Query 실패·browser abort가 접수 취소는 아니다.
Upload의 Created/ArtifactView로 201/200을 구분하고, Delete는 각 target/scope DeletionView를 제공한다.
새 GenericResult/BaseUseCase·모든 작업의 interface·빈 package/Port를 미리 추가하지 않는다.
module.go 공개 조립·nested internal 경계와 platform 기술 소유권을 유지한다.

Upload는 file-first/metadata-first·actual 50MiB/hash·optional nullable filename·role별 dialect를 검증한다.
inbound adapter가 stream Close를 소유하고 반환 전에 작업을 join한다. HTTP request/reader/callback을 Worker에 보관하지 않는다.
검증된 Object 준비 후 짧은 Tx에서 현재 Guard/Session·generation/slot·key를 다시 확인한다.
commit UNKNOWN은 원 key/권위 fence로 복구하며 미참조 SELECT 0건만 보고 final Object를 삭제하지 않는다.

Session/Artifact 응답은 닫힌 known DTO, raw-only/Session deletion target/scope는 별도 제약이다.
보조 role/canValidate는 snapshot 힌트이며 TTL equality에서 raw 불가·실제 접수 권한/버전 실행 보증 아님을 유지한다.
coverage는 verified role/Session publication에서 투영하고 detection 근거가 없으면 null이다. quality 미완료는 409이며 200 빈 report가 아니다.
Retry 410은 userAction/occurredAt까지 있는 전용 DTO다. ErrorResponse와 Domain/Store 오류를 직접 alias/직렬화하지 않는다.
source/계산 fingerprint와 public NUL/colon legacy mapping·첫 policy resolve·Run/attempt/result/ACK identity를 섞지 않는다.

## 검증·전파·남은 작업

Context checker는 예제 116개·schema 사례 39개·위험 변이 20개와 operation/auth metadata·stream/control 선언을 정적으로 검사했다.
실제 JWT/authority·IANA/int64 상한·duplicate JSON key·multipart framing/bytes·hash/TTL·DB/SQL/Guard/UNKNOWN·Storage/Compute는 검사하지 않는다.
TR-PLAN-IMPORT-HTTP-001~024는 새 **미실행 semantic 계획**이며 기존 TR-ACC·IC/IUC/IMP 계획을 대체하지 않는다.
실제 PS gate 회귀는 checker 호출/실패 전파와 snapshot 존재/일치 검증이며 새 Go 업무 HTTP 수용이 아니다.

새 draft 분류는 [integration 선행 PR #58](https://github.com/refinvest-dev/integration/pull/58)의 정확한 파일명·Core snapshot과
실제 PS optional gate를 따른다. Context preview는 integration main을 사용하므로 분류 PR 선반영이 필요하다.
직전 Context 문서의 Core [snapshot #127](https://github.com/refinvest-dev/core-api/pull/127)도 별도 반영 대상이다.
후보 Core를 고정한 integration 검증과 기본 main 조합의 성공을 구분하며 실패를 성공으로 취급하지 않는다.
Go Context snapshot 체계를 새로 구축하거나 수동으로 Core snapshot을 조기 수정하지 않는다.

다음은 선행 분류/문서 snapshot 반영·CI 재확인, authority/profile·공통 control/쓰기 선형화·public mapping의 채택 리뷰,
실제 소비자의 저장/Tx·전체 writer/lock/count/closure/read snapshot·Worker 실행 명세다.
승인한 범위와 수용 조건을 명시해 구현 단계로 전환하기 전 새 Store/API/Worker를 만들지 않는다.

## 후속 관측과 저장 상세화

위 선행 의존의 반영 상태는 [2026-11-10 전파 기록](../../engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md)을 따른다.
Core #127·integration #58·Context #59·Go #38은 merge됐고 preview가 복구됐다. 최신 Context/Core #128 후보의
sync/smoke와 collector는 성공했으나 관측 시 #128은 미병합이다. 이전 main 성공의 실제 Context SHA와 구분한다.
[저장/Tx 상세 검토](importing-storage/README.md)에 실제 소비자 Port·일반 Update/Admission/Publication·
전체 lock/시각·Object adoption/UNKNOWN·Stage/ACK·legacy 인계를 작성했다. Worker 실행 카드·실제 SQL와
authority/정책/운영 수용은 후속이며 static 성공/문서 merge로 새 업무 코드를 시작하지 않는다.

[최신 main 재검증](../../engineering/IMPORT_CONTRACT_PROPAGATION_REVIEW.md#main-반영-후-재검증-완료)에서는
Core #128·Go #39 merge 후 main SHA 고정 sync/smoke 성공을 확인했다. 위 미병합 표기는 이전 관측이다.
[Worker 실행 명세](normalization-worker/README.md)도 상세화했으며 실제 Port/SQL·authority/정책 수용·업무 구현은 후속이다.
