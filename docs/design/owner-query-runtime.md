# Owner Query Main 연결과 서비스 E2E

상태: ADR-086·Go ADR-0007에 따른 두 metadata GET의 명시 Main 연결 설계. [구현/서비스 수용](../../engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)을 완료했으며 운영 활성화는 별도다.
선행 [Core #150](https://github.com/refinvest-dev/core-api/pull/150)의 병합 commit은
`65d3ce11da167e892eae1b814ed71145e2cc4ce9`다. 제품 정책은 Context가 소유한다.

## 명시 선택과 설정 수명

API는 `TRADING_REVIEW_API_MODE=health-only|owner-query`로 기능을 선택한다. 생략 시 기존 health-only다.
owner-query는 `TRADING_REVIEW_OWNER_QUERY_FILE`의 절대 로컬 경로를 반드시 요구한다.
파일 존재만으로 기능을 켜지 않는다. health-only에 파일만 설정한 부분 구성은 거절한다.
Worker는 API 전용 설정으로 route/job를 켜지 않고 기존 standby를 유지한다.
환경 입력은 기존 ReadSettings에서 한 번 고정하고 신뢰 파일도 같은 startup parent 안에서 한 번 읽는다.

파일은 64 KiB 이내 UTF-8 JSON의 단일 object다. duplicate/unknown/case/type/Unicode/추가 JSON을 거절한다.
파일 경로·내용·인증 자격·PEM·raw I/O 오류를 로그/오류에 노출하지 않는다. 생성·환경 수정·hot reload는 하지 않는다.
운영자는 service account만 읽고 승인된 배포 주체만 바꿀 수 있는 로컬 파일/부모 ACL을 제공해야 한다.
파일 접근은 regular file·크기·로컬 경로와 Root containment를 검사한다. ACL 검증·파일시스템 I/O 선점·운영 신뢰 검토를 완료했다는 뜻은 아니다.

## 신뢰 파일의 내부 형식

필드는 아래와 같이 모두 명시한다. 이는 Go 구성 형식이며 새 API/token/hash profile이 아니다.

| 필드 | 값 |
|---|---|
| `tlsCertificate`, `tlsPrivateKey` | Go server의 PEM chain/key. Core 위임 signing private key를 공급하지 않음 |
| `keys` | 1~32개의 `issuer`, `kid`, `publicKey`(PKIX RSA PUBLIC KEY) |
| `callers` | 1~64개의 `id`, `credentials`(1~2개), `readAllowed` |
| `authorityEndpoint`, `authorityRootCAs`, `authorityCredential` | 고정 Core HTTPS check path, 명시 CA PEM, 분리된 Go→Core credential |
| `requestTimeout`, `authorityTimeout` | 양수 duration 문자열. authority≤request<HTTP write timeout |
| `maxInFlight`, `authorityConnections`, `maxConnections` | 각 1~1024의 명시 기술 한계 |

PEM·credential은 파일 안에 포함해 여러 파일의 혼합 snapshot을 피한다. TLS1.2 이상·HTTP/1.1만 제공한다.
API/Worker/Compute/브라우저 credential을 재사용하지 않으며 원 caller와 authority credential의 동일 값도 startup에서 거절한다.
기존 Gate가 RSA2048~4096/E65537·credential 형식·issuer/kid uniqueness를 검사한다. TTL60/leeway5/4096bytes는 유지한다.
신뢰 snapshot의 교체는 새 파일을 검증한 프로세스를 준비해 drain/restart하는 절차다. fleet 전파·긴급 철회·rotation 리허설은 별도다.

## 준비·listener·종료

설정 검증 → 신뢰/PEM 준비 → pool/Runner → 기존 NewOwnerQueryHTTP → TLS listener 공개 순서다.
같은 유한 startup parent를 사용하고 실패하면 소유 자원만 역순 정리한다. authority의 사용자별 allow를 startup probe/cache로 만들지 않는다.
요청은 기존 service/JWT/caller→Core authority→Go owner/parent/현재 Guard 순서를 따른다.
readyz는 capability 준비·현재 DB 기술 probe·비draining만 나타낸다. authority 장애나 Member 차단은 요청에서 판정한다.

Listener는 살아 있는 TCP 연결 수를 제한하고 초과 연결을 닫는다. Handler의 논리 admission과 별도다.
기존 read-header/write/idle budget·header 상한을 유지하며 TLS 종료 후에만 두 GET을 처리한다.
종료는 신규 admission 중단→HTTP drain/join→authority client close→pool close다.
ErrUndrained에서는 미종료 handler가 빌린 자원을 먼저 닫지 않는다.

## 검증 경계

Go 검사: 기본 health-only 회귀, 부분 설정/Worker, strict config·PEM·자격 분리, startup 실패/정리,
실제 Main TLS 두 GET·미지원 경로, authority 장애 중 readiness, 연결 제한·drain/cancel·owner close 순서를 확인한다.
서비스 E2E는 integration sync 후 생성한 테스트 키·격리 DB·Core의 실제 issuer/security/proxy/primary authority를 조립한다.
fixture 조립과 운영 Core 설정, production 키/회원 초기화·DB history/ID·단일 writer/backup restore·부하 수용은 구분한다.
목록·쓰기·Import·Worker를 이 read scope로 공개하지 않는다.

[Core 일반 Main16개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_MAIN_VERIFICATION.md)·[snapshot 교체/fleet13개](https://github.com/refinvest-dev/core-api/blob/4537dd3a83d7b3b8040b503f54bb70a1d6dbf7cc/engineering/OWNER_QUERY_ROTATION_VERIFICATION.md)를 후속 격리 수용했다. 같은 build의 trust 구성 세대 검증이며 실제 secret/회원/DB/단일 writer/운영 인계는 별도다. [Go 검증 기록](../../engineering/OWNER_QUERY_RUNTIME_VERIFICATION.md)의 시점별 범위를 따른다.

## Import Artifact 업로드 선택

ADR-095 내부 업로드는 같은 owner-query TLS listener와 admission gate를 사용한다. 보호된 owner 구성에서
`importArtifactUploadEnabled`를 `true`로 지정하고 `importArtifactUploadSettings`를 공급한다.
`callers[]`의 `uploadArtifactAllowed`는 `core-api`에만 명시적으로 부여할 수 있다. 활성화 시 기존
`snowflakeNode`와 `snowflakeTimeout`도 필요하다. 업로드만 선택하면 Import 생성의 pin 설정은 필요 없다.

| 설정 | 준비 기준 |
|---|---|
| `root`, `storageId` | 절대 경로와 Recovery Worker가 공유하는 저장소 UUID. 기존 `objects`, `go-upload-staging`, `go-upload-discard`, `go-upload-locks` 디렉터리와 줄바꿈 없는 UUID를 담은 `go-upload-storage-id`를 사전 준비한다 |
| `keyFile`, `keyVersion` | 별도 보호 경로의 정확히 32바이트 AES 키 파일과 해당 키의 버전. 파일 형식은 raw binary다 |
| `candidateTTL` | 후보의 복구 유예 기간. `requestTimeout`보다 길게 지정한다 |

키 바이트는 파일에서 한 번 읽으며 owner JSON·`.env`에는 넣지 않는다. 키 파일은 심볼릭 링크가 아닌
regular file이어야 하며 POSIX에서는 group/other 권한을 허용하지 않는다. 배포 주체가 보호된 부모 경로와
Windows 서비스 계정 ACL을 제공한다. Core가 이 Object를 읽는 환경에서는 Core PKCS#12에 같은 버전과
키가 필요하다. 키 교체는 새 snapshot을 배포해 drain/restart하고, 기존 Object의 소비자는 이전 버전을
그 사용 기간 동안 유지한다.

Main은 저장소의 UUID와 사전 준비 상태, 관련 DB 테이블의 가시성, Member 잠금 함수의 실행 권한을
listener 공개 전에 확인한다. 기존 `maxInFlight`는 업로드와 다른 내부 요청이 공유한다. 종료는 HTTP
drain/join 후 authority client와 업로드 root를 닫고 pool을 닫는다.
[Go 검증 기록](../../engineering/IMPORT_ARTIFACT_UPLOAD_HTTP_VERIFICATION.md#main의-활성화와-종료)

## Raw-only 삭제 선택

ADR-098 내부 `DELETE /internal/trading-review/v1/source-artifacts/{artifactId}`는 같은 listener와 admission gate를 쓴다.
보호된 owner 구성에서 `importArtifactDeleteEnabled`를 `true`로 지정하고 `callers[]`의 `deleteArtifactAllowed`를
`core-api`에만 명시적으로 부여한다. 활성화 시 `snowflakeNode`와 `snowflakeTimeout`이 필요하며 업로드·생성 설정은
필요 없다. 이 permission은 다른 operation을 열지 않고, 다른 permission이 이 operation을 열지도 않는다. 기본값은 비활성이며
Auth의 Member 잠금 함수가 확정되기 전에는 운영 활성화를 하지 않는다.
[Go 검증 기록](../../engineering/RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)

## ImportSession 삭제 선택

ADR-100 내부 `DELETE /internal/trading-review/v1/import-sessions/{sessionId}`는 같은 listener와 admission gate를 쓴다.
보호된 owner 구성에서 `importSessionDeleteEnabled`를 `true`로 지정하고 `callers[]`의 `deleteImportSessionAllowed`를
`core-api`에만 명시적으로 부여한다. 활성화 시 `snowflakeNode`와 `snowflakeTimeout`이 필요하다. 이 permission은 다른 operation을
열지 않는다. 기본값은 비활성이며 요청 진행에는 `import-session-deletion` Worker가 따로 필요하다. Auth의 Member 잠금 함수를
운영에 설치하기 전에는 운영 활성화를 하지 않는다.
[Go 검증 기록](../../engineering/IMPORT_SESSION_DELETION_HTTP_VERIFICATION.md)

## Import 검증 접수 선택

ADR-099 내부 `POST /internal/trading-review/v1/import-sessions/{sessionId}/validation`은 같은 listener와 admission gate를 쓴다.
보호된 owner 구성에서 `importValidateEnabled`를 `true`로 지정하고 `callers[]`의 `validateImportAllowed`를 `core-api`에만
명시적으로 부여한다. 활성화 시 `importValidateSettings`가 필요하다. 승인된 pin catalog를 읽기 위한 세 build SHA-256과
RetryPolicy(`retryPolicyVersion`, `maxAttempts`, `maxElapsedSeconds`, `initialDelaySeconds`, `maxDelaySeconds`, `jitter`),
결과 전달 정책(`maxAcceptedPayloadBytes`), 새 Run에 기록할 결과 쌍(`resultVersionPin`)이다. 기본값이 없어 하나라도 빠지면 시작하지 않는다.
지금 배포 값은 V1이며 V2는 [켜기 전 확인 목록](normalization-worker/result-v2-supplement.md#켜기-전에-확인할-것)을 마친 뒤 선택한다. ID를 발급하지 않으므로
`snowflakeNode`는 받지 않는다. 이 permission은 다른 operation을 열지 않고 다른 permission이 이 operation을 열지도 않는다.
기본값은 비활성이며 Auth의 Member 잠금 함수가 확정되기 전에는 운영 활성화를 하지 않는다.
[Go 검증 기록](../../engineering/IMPORT_VALIDATE_HTTP_VERIFICATION.md)

## Import 재시도 접수 선택

ADR-110 내부 `POST /internal/trading-review/v1/import-sessions/{sessionId}/retry`는 같은 listener와 admission gate를 쓴다.
보호된 owner 구성에서 `importRetryEnabled`를 `true`로 지정하고 `callers[]`의 `retryImportAllowed`를 `core-api`에만 준다.
`importValidateSettings`를 함께 쓰므로 `importValidateEnabled` 없이는 시작하지 않는다. 기본값은 비활성이며, 정책은 검증 접수와
Normalization Worker가 켜진 뒤에만 켜도록 한다.
[Go 검증 기록](../../engineering/IMPORT_RETRY_ADMISSION_VERIFICATION.md)

## 장부 Revision 조회 선택

ADR-103의 두 GET은 같은 listener와 admission gate를 쓴다. 둘은 따로 켜며 기본값은 비활성이다.

| 선택 | 여는 operation | `callers[]`의 권한(`core-api`만) |
|---|---|---|
| `ledgerRevisionGetEnabled` | 단건 | `getLedgerRevisionAllowed` |
| `ledgerRevisionListEnabled` | Book별 목록 | `listLedgerRevisionsAllowed` |

목록을 켜면 `ledgerRevisionListResponseBytes`(1 byte~128 MiB)가 필요하고, 끄면 받지 않는다. 넘는 응답은 자르지 않고 `503`이다.
[Go 검증 기록](../../engineering/LEDGER_REVISION_READ_VERIFICATION.md)

## 분석 접수·조회 선택

ADR-102·106·107·108의 아홉 operation은 같은 listener와 admission gate를 쓴다. 두 선택 모두 기본값은 비활성이다.

| 선택 | 여는 operation | `callers[]`의 권한(`core-api`만) |
|---|---|---|
| `analysisReadEnabled` | Run 상태·목록 | `getAnalysisRunAllowed`, `listAnalysisRunsAllowed` |
| | Review, Metric, pair 목록 | `getAnalysisReviewAllowed`, `getAnalysisMetricAllowed`, `listAnalysisPairsAllowed` |
| | ReviewUnit 목록·상세 | `listAnalysisUnitsAllowed`, `getAnalysisUnitAllowed` |
| | ReviewUnit의 근거 | `getAnalysisUnitEvidenceAllowed` |
| `analysisAdmissionEnabled` | 분석 접수 | `admitAnalysisAllowed` |

- 접수는 `analysisReadEnabled`도 `true`여야 켤 수 있다. 완료한 분석을 볼 수 없는 상태로 접수를 열지 않기 위해서다. 반대로 조회만 켤 수 있어,
  접수를 닫은 뒤에도 이미 만든 결과를 보여 줄 수 있다.
- 접수는 Run ID를 발급하므로 `snowflakeNode`와 `snowflakeTimeout`이 필요하다. 조회만 켜면 받지 않는다.
- 접수는 process 환경의 [접수 설정](../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md#설정)도 필요하다. 승인한 version set, 시간대 version, 거래 수 한도가
  하나라도 없거나 잘못되면 시작하지 않는다.
- permission은 하나의 operation만 열고, 그 operation의 선택이 꺼져 있으면 시작하지 않는다.
- `maxInFlight`와 `authorityConnections`는 다른 내부 요청과 공유한다.

설정은 운영 활성화가 아니다. 켜기 전의 조건은 [검증 기록](../../engineering/ANALYSIS_OWNER_RUNTIME_VERIFICATION.md#켜기-전에-남은-것)에 있다.
