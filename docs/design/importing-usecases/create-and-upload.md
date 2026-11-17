# Import 생성·Artifact 업로드

[공통 기준](README.md)을 함께 읽는다. 이름/필드·Go 호출 형태는 검토안이며 wire 정의는 [API 매핑](api-mapping.md)에서 구분한다.

## CreateImportSession

[ADR-084 Create 정책](https://github.com/refinvest-dev/context/blob/45473fb6f180cb2374e4b60ff1b2f9734edf8fab/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)과 [Go 연결](../../../engineering/IMPORT_CREATION_POLICY_REVIEW.md)이 아래 source 관측/미결 표기의 Create 부분보다 우선한다. Upload·Validate/Retry 전체는 해당 초안/후속 조건을 유지한다.

목적: 검증된 owner의 현재 Book 아래 입력 의미·정책을 고정한 RECEIVED Session을 만든다. caller는 Core/Gateway 중계다.

| Command 값 | 출처·규칙 |
|---|---|
| Actor, BookID, Key | 검증된 caller, path, Idempotency-Key |
| SourceTimezone, ReviewTimezone | body 필수 IANA ID. filename·브라우저·Book에서 추론하지 않음 |
| DeclaredPositionMode | body 필수. MVP ONE_WAY와 Book 조합 대조 |
| DataPolicyVersion | optional nullable exact ID. 생략 시 선택한 immutable ID를 영속 pin |
| ClientRequestReference | optional nullable·유효 Unicode scalar 최대 100. strict encoding·null/empty 동등성·원문 보존은 ADR-084 채택 |

Result 우선안은 SessionID receipt다. 현재 full Session response는 별도 Get Query/view로 조립한다.
owner/ID/createdAt/version/retention·masking·deletion 정책·계산 VersionSet은 client 입력으로 받지 않는다.
Session reviewTimezone을 Book 값과 같게 강제하는 새 규칙도 추가하지 않는다.

순서는 인증/입력→현재 Account·Book Guard→멱등 row 비교→새 Session와 mapping→commit이다.
두 artifact slot은 비어 있고 validation/Compute 호출은 없다. ID/시각·버전 resolver는 주입하며
Domain New에 명시 값으로 전달한다. version registry의 외부 I/O가 있다면 Tx 밖에서 준비하고 최종 pin/admission을 검증한다.
source는 `TradingDataPolicy()` 상수와 `versions.currentJson()`을 생성 시 저장한다.
Go에서 모든 정책을 mutable current로 재조회하거나 반대로 검증되지 않은 client ID를 pin하지 않는다.

같은 key/같은 의미 payload는 최초 Session과 현재 허용 상태다. 다른 payload는 409이고 새 Session을 만들지 않는다.
null policy를 나중 시점 current로 재해석하면 같은 원요청의 replay가 달라질 수 있으므로
요청 fingerprint와 처음 resolve된 pin의 관계를 저장 설계에서 명시한다(현재 source는 resolved policy를 fingerprint에 넣음).

absent/foreign 404, owned 삭제 410, 잘못된 zone/mode·지원 안 되는 version은 정본 safe 입력 오류다.
ADR-084는 신규/replay의 ACTIVE parent·archive 차단/기존 Create 오류 호환을 유지한다. 그 오류로 Tombstone/삭제 작업을 만들지 않으며 terminal/raw-only replay를 신규 실행으로 해석하지 않는다.
commit 전 오류는 Session/mapping 전체 rollback, UNKNOWN은 같은 key 복구, commit 후 취소/조회 실패는 접수를 되돌리지 않는다.

수용: 같은 key 동시 생성/다른 Book payload, replay 시 current policy 변경, 부모 삭제와 생성 경합,
잘못된 zone/Restore 오류·actor 혼동, commit UNKNOWN/응답 유실 뒤 단일 Session 유지.
[source Create](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt), [request DTO](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/CreateTradingImportSessionRequest.kt), [controller](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingBookImportController.kt).

## UploadImportArtifact

목적: 기존 RECEIVED Session의 TRADE_HISTORY 또는 POSITION_HISTORY slot 하나에 실제 검증된 raw를 등록한다.
두 role 모두 채워도 자동 Validate하지 않는다. VALIDATING 뒤 교체·추가 업로드는 정상 수용 경로가 아니다.

| Command 값 | 의미 |
|---|---|
| Actor, SessionID, Key | 인증 경로·path·command key |
| Source | 한 번 읽는 bounded stream/resource. HTTP request·multipart 구현 자체를 넘기지 않음 |
| Metadata 획득 능력 | role, filename, contentType, byteSize, sha256, dialectCandidate. metadata-last도 처리할 후보 |

public multipart는 metadata JSON과 file이 필요하다. 현재 Core parser는 양쪽 part 순서를 지원하며
file을 staging까지 소비한 뒤 deferred metadata를 읽을 수 있다. Go는 metadata-first만 강제해 호환성을 바꾸지 않는다.
Application의 작은 consumer interface/함수로 `Read`와 후행 metadata 획득 의미를 표현하는 우선안이다.
MIME·http.Request·JSON node를 Domain/Use Case에 전달하지 않는다. 정확한 메서드/오류 타입은 consumer 구현 시 확정한다.
filename은 문서/스키마의 필수성 충돌이 있으므로 [리뷰 IUC-R01](review-and-acceptance.md)을 먼저 해결한다.

stream 소유자는 HTTP adapter다. 모든 경로에 Close를 보장하고 Use Case는 반환 전에 읽기/작업을 끝내며
stream/callback을 goroutine·Worker에 넘기지 않는다. 표준 io.Reader는 ctx를 받지 않으므로
transport/read deadline과 취소 시 Close의 동작을 실제 전송 경로에서 검증한다.
deferred metadata/parser 오류는 port가 처리할 safe 입력 의미로 변환한다. domain 오류로 I/O를 가장하지 않는다.
Core 중계도 전체 파일을 heap에 올리지 않으며 끊긴 upstream/downstream와 drain 상한을 테스트한다.

1. 서비스/actor·owner·Account/Book/Session의 현재 접근/업로드 상태를 preflight한다. 아직 slot/멱등 claim을 소비하지 않는다.
2. Tx 밖에서 제한된 encrypted staging/resource로 읽으며 실제 raw byte size/hash를 계산한다.
   artifact 상한은 **52,428,800 bytes**, metadata의 선언 크기만 믿지 않는다. 초과는 최대 한계 감지 후 중단한다.
3. 두 part와 끝 경계·metadata 형식/allowlist·file content type·role별 dialect를 확인하고 선언 size/hash와 대조한다.
   Compute가 actual dialect/source schema를 판정하며 Go가 CSV 계산을 복제하지 않는다.
4. private Object encryption·write·verification을 완료한다. SDK I/O는 Tx 밖이며 publication 후보를 cleanup 가능한 상태로 추적한다.
5. 짧은 Tx에서 현재 parent chain/Session Guard·generation·slot·멱등 payload를 다시 확인한다.
   신규 Artifact UPLOADED/Session 상태·mapping을 원자 저장하거나 기존 artifact replay를 선택한다.
6. commit 후 신규 ArtifactView+Created=true 또는 기존 View+false를 반환한다. DB에 채택되지 않은 임시/후보 Object는 정리한다.

현재 Core는 promote/exists 뒤 짧은 Tx를 쓰고 replay/예외에서 cleanup한다. 이것만으로 모든 장애의 실제 부재가
검증됐다고 하지 않는다. Go에서는 staging/final resource·DEK의 durable orphan reconciliation, 참조 검증·grace/lease가 필요하다.
DB Tx 실패가 Object rollback을 의미하지 않는다. commit UNKNOWN이면 미참조 SELECT 0건만 믿고 final Object를
즉시 삭제하지 않는다. 원래 key/unique fence로 채택 여부를 해소하고 unresolved 후보는 재시도 가능한 cleanup으로 남긴다.
cleanup 오류는 원래 성공/실패를 덮어 중복 업로드를 유발하지 않도록 별도 관측/복구한다.

Result는 `ArtifactView + Created bool` 후보이며 handler가 201/200과 response DTO로 변환한다.
같은 session/role/hash의 artifact identity와 같은 key의 payload 동등성은 다르다.
현 fingerprint는 size/contentType/dialect도 포함하고 filename은 제외한다. 같은 key에서 metadata를 바꾸면
payload conflict일 수 있으나 다른 key의 같은 role/hash는 기존 artifact 경로다. 기존 pin/descriptor를 덮어쓰지 않는다.
slot의 다른 hash는 ARTIFACT_ROLE_CONFLICT다. retention/deletion/validation 뒤 replay의 허용 순서도 후속 리뷰한다.

외부 정상 응답 전에 실제 Object 검증·DB 등록을 끝낸다. 50MiB 초과 413, 미지원 type 415,
hash/size 불일치 422 CHECKSUM_MISMATCH, multipart/key 형식 400, 상태/slot/payload 충돌 409,
의존성 장애 503을 정본과 대조한다. resource 삭제 410의 operation별 OpenAPI 누락은 [API 표](api-mapping.md)의 차이다.
로그에 filename·bytes·전체 hash·object key·DEK·signed locator를 남기지 않는다.

수용: 두 part 순서/중복 part/잘린 body, 실제 상한 ±1 byte, hash/크기·type 불일치,
중복 role/hash와 변경 metadata/key, 업로드 중 부모 삭제/Validate, Object 성공 후 DB 실패/UNKNOWN,
commit 뒤 disconnect/cleanup 실패에서 slot·mapping·실제 Object가 안전하게 수렴해야 한다.
[source Upload](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/upload/UploadTradingImportArtifactService.kt), [stream command](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/inbound/importsession/upload/UploadTradingImportArtifactCommand.kt), [controller/parser 경계](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/adapter/web/src/main/kotlin/com/refinvest/core/tradingreview/adapter/web/importsession/TradingImportSessionController.kt).
