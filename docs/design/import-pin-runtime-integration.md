# Import pin runtime 연결 설계와 활성화 조건

상태: **ADR-0007 startup/활성화 정책 채택·pin config/명시 준비 격리 구현(2026-11-23)**.
[확정 정책](../adr/0007-capability-startup-and-activation.md)·[정책 검토/미실행](../../engineering/RUNTIME_ACTIVATION_POLICY_REVIEW.md)을 따른다.
[ADR-0005](../adr/0005-protected-import-pin-installation.md)·[34번 installer](../architecture/34-import-pin-installer.md)를 적용할 다음 경계를 구체화한다.
[초기 source 검토](../../engineering/IMPORT_PIN_RUNTIME_READINESS_REVIEW.md)와 후속 [36번 구현](../architecture/36-import-bootstrap-preparation.md)·[실제 검증](../../engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)을 구분한다.
전용 설정/준비와 [기능별 startup·cleanup](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)을 [Import 생성 Main 선택](../../engineering/IMPORT_CREATE_RUNTIME_VERIFICATION.md)에 연결했다. 실제 승인 공급·Core 권위와 중계의 서비스 수용·운영 인계는 후속이다.

## 현재 코드와 준비의 의미

현재 Main → config.ReadSettings 한 번/Settings.Runtime → Run/prepareRuntime의 단일 parent → open의 pool/Runner·health handler → 같은 parent의 listener bind/확인 → process Context의 Serve 흐름이다.
pin installer·importing.NewCreator는 bootstrap.PrepareImportCreator에서도 명시 조립하며 in-process 테스트로 검증했다. Main에는 연결되지 않았다.
API readyz는 DB 기술 Tx 검사이고 Worker는 job 없는 standby/ready 503이다.
installer 성공은 공급 snapshot이 입력 계약을 만족했다는 뜻이다. 권위·business schema·ID 인계·HTTP 준비 완료를 뜻하지 않는다.

| 경계 | 현재 사실 | 활성화 전 필요한 것 |
|---|---|---|
| 공급 | whole Schema/hash/terms·protected exact approval record 비교·local FD/handle 검증 구현 | 실제 승인 catalog/report·승인 발행/회수 권한·mount/ACL·실제 배포 대응 |
| 요청 권위 | Create에 필수 AuthorizeOwner callback, ingress/Member는 실험/후속 계약 | 검증한 서비스/사용자 위임과 현재 Member 판정. raw ownerId·항상 성공 callback 금지 |
| DB | Native Store/receipt를 disposable schema에서 검증 | 실제 target/history·TR 관계·제약/legacy 읽기·최소 권한·인계 절차 |
| ID | durable allocator와 per-node Tx. Next는 기존 state만 사용하고 missing에는 0·ErrState | 실제 registry/high-water·별도 초기화/seed 준비·권한/reset/restore 통제 |
| 프로세스 | health-only runtime·drain/join/pool 수명 구현 | 실제로 제공할 capability의 필수 의존성과 준비 실패/노출 정책 |

DB ping이나 installer 준비를 성공시킨 뒤 위 미충족 경계를 생략해서는 안 된다.
원 receipt 유효성·신규 접수 가능성·후속 실행 가능성·프로세스 가용성은 서로 다른 판단이다.

## config와 신뢰 입력 경계

명시 소비자는 typed config.ImportPins와 LoadImportPins/LoadImportPinsWithDotEnv를 사용한다. 기존 process env → .env 우선순위,
명시 empty 값 우선·64 KiB dotenv·값을 숨긴 오류를 유지한다. Domain/Application/installer가 직접 getenv/dotenv를 읽지 않는다.
manifest default/policyBindings가 profile 선택을 소유하므로 별도 env로 profile/current/pin JSON을 덮어쓰지 않는다.

아래 네 키는 **전용 pin 로더에서만 소비하는 확정 입력**이며 모두 필수·기본값 없음이다.
기존 runtime Config.Load는 소비하지 않는다. .env.example은 health-only runtime 예제로 유지했고 실제 설정/환경 파일은 변경하지 않았다.

| 명시 소비자의 입력 | 검증/책임 |
|---|---|
| TRADING_REVIEW_IMPORT_PIN_DIRECTORY | normalized absolute local artifact 경로. 실제 읽기/entry/동시 교체 검사는 installer |
| TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE | artifact 밖의 protected record 절대 경로. JSON/env inline 승인 목록 금지 |
| TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256 | 파일 밖의 검토한 anchor. 누락/빈 값·잘못된 형식에 자동 재계산/record 값 fallback 없음 |
| TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT | positive 준비 예산. startup 전체 예산 안의 child deadline이며 Run/attempt/lease timeout과 다름 |

위 값은 한 조합이다. 전용 로더는 부분 설정/빈 anchor/가짜 default를 거절한다. normalized absolute local path·lowercase 64 hex·positive duration을 검사하고 실제 파일/승인은 installer가 검증한다.
사용하지 않는 role에 pin 파일을 전역 필수로 요구하지 않는다. 경로의 존재만으로 기능을 켜는 암묵 enable도 만들지 않는다.
role별 capability 구성의 구체 API/플래그는 실제 consumer와 함께 정한다. 미사용 enable flag·일반 서비스 registry를 먼저 만들지 않는다.

actual producer/reader/Compute build는 위 설정 문자열과 **별개의 신뢰된 배포 확인 입력**이다.
환경변수의 build SHA 문자열·approval record의 build·candidate evidence를 복사해 actual이라고 이름 붙이는 것만으로 측정이 되지 않는다.
확인 경로/최종 artifact 종류·SHA 대상·플랫폼·배포 대상과의 대응을 명시하고 그 결과를 installer Options.ActualBuilds에 주입한다.
직접 binary 측정과 image digest는 대상이 다르며 서로 대신 비교하지 않는다. Go producer/reader가 같은 배포물이라면 두 역할에 같은 digest를 쓸 수 있다.
실제 Compute image 혼재/교체·dispatch 가능 대상과 현재 차단은 실행 admission의 별도 계약이다.

## 확정한 시작·조립·정리 정책

```text
같은 설정 입력의 typed config·필요 capability/신뢰 구성 검증
  → 하나의 유한 startup parent Context
  → pool/Runner·필수 기술 의존성 준비
  → parent 이하 child budget의 pin 준비·모듈 root/handler 조립
  → parent/필수 준비 확인
  → listener 공개·요청 수락(Worker는 실제 등록 job만 시작)
```

이는 ADR-0007의 확정 정책이다. 독립 단계의 순서는 실제 의존성에 맞추되 하나의 parent 예산을 유지한다.
현재 prepareRuntime이 parent를 소유하고 open은 이를 빌린다. 같은 parent로 pool/handler·listener bind를 준비하고 공개 전 취소/만료를 확인한다.
PrepareImportCreator도 유한 parent/child를 요구하지만 Main에 실제 등록하지 않았다. 기존 호환 loader를 여러 번 호출하는 대신
같은 Settings.Runtime/ImportPins를 사용하는 통합 시험을 수행했다. 업무 readiness/권위/운영 활성화는 계속 별도다.
정확한 전체 timeout 수치는 실제 소비 범위/측정으로 정하며 현재 health-only 기본값 5초를 임의로 변경하지 않는다.

파일 I/O는 business Tx 밖에서 완료한다. snapshot을 준비하기 위해 새 Session·Run·원 request mapping을 만들지 않는다.
startup/readiness 검사에 Snowflake.Next·Create·Compute 실제 업무 제출을 사용하지 않는다.
준비 중 외부 자원은 그 단계가 소유하고 반환 전 Close한다. 프로세스 bootstrap의 pool 소유자는 listener 실패·후속 조립 실패에도 pool을 정리한다.
명시 PrepareImportCreator는 전달된 pool/Runner를 빌려 쓰므로 실패/성공 시 닫지 않는다. 이 차이를 호출자 cleanup 책임과 혼동하지 않는다.
요청 Context는 준비 Context와 별개다. 완료된 resolver는 준비 Context를 보유하지 않으며 기존 수명/Close 구현을 재사용한다.
API 종료는 기존 admission 중단→제한 drain→handler join→pool Close를 유지한다. 미종료 handler보다 pool을 먼저 닫지 않는다.

bootstrap은 모듈 root 공개 API만 호출한다. 자기 internal/composition이 Store/Use Case·안전한 오류를 연결하고
Domain/Application은 검증한 작은 함수/capability만 받는다. 모듈 root를 런타임 service locator로 전달하지 않는다.
Member DB 직접 조회·항상 성공 authorizer·메모리 ID fallback·test schema 자동 생성으로 연결을 성립시키지 않는다.

## 시작 실패·readiness와 원 receipt

다음 표는 ADR-0005/0007을 적용할 **확정 정책**이다. health-only 기술 수명 적용과 실제 Import 활성화 수용을 구분한다. 새 public 상태/오류/endpoint나 runtime role enum은 추가하지 않는다.

| 상황 | 확정 정책/유지할 의미 |
|---|---|
| 현재 health-only API 또는 standby Worker | 기존 동작 유지. 사용하지 않는 pin을 요구하거나 기술 ready를 업무 준비 완료로 바꾸지 않음 |
| 해당 role이 신규 Import를 제공하도록 구성됨 | 필수 공급·권위/DB/ID 준비 실패 시 신규 접수 준비 완료로 노출하지 않음 |
| 필수 조립이 startup에서 실패 | listener 공개 전에 안전하게 실패하고 소유 자원을 역순 정리. 자동 old-release fallback·가짜 resolver·암묵 receipt-only downgrade 없음 |
| 독립적인 조회/복구 capability를 제공할 필요가 있음 | 실제 consumer/권위/읽기 의존성이 갖춰진 별도 명시 조립으로 설계. 이 문서가 새 mode나 endpoint를 만들지는 않음 |
| 원 known key replay | 현재 authority/parent Guard·원 receipt/읽기 metadata로 판단. current pin/report/binary를 새 유효성 조건으로 붙이지 않음 |
| advisory miss 뒤 공급 준비 실패 | 기존 bounded replay-only fence 확인을 보존. miss rollback·원 오류/UNKNOWN 의미를 유지하며 새 key/ID로 재접수하지 않음 |
| 이미 접수된 실행·배포 회수 | 원 pin/terms와 해당 실행의 현재 지원/차단 계약 적용. static snapshot·readiness가 실행 취소/철회 장치라고 보지 않음 |

startup 실패로 어떤 프로세스가 요청을 받지 못하는 가용성 문제와 원 receipt를 손상/미지원으로 판정하는 문제를 혼동하지 않는다.
현재 runtime에는 업무 readiness gate가 없다. 한 bool로 공급·DB·권위·사용자별 접근 허용·실행 지원을 합치지 않는다.
각 요청의 current authority/Guard를 startup 성공으로 캐시하거나 readiness를 사용자 인증 증거로 사용하지 않는다.
readiness는 원 JSON/경로/승인 기록·token을 외부에 노출하지 않는다. 실제 HTTP 오류/code/trace는 Context 정본과 consumer에서 검증한다.

초기 업무 readiness는 필수 capability 준비 완료·bounded 기술 DB probe·비draining이다. 사용자별 authority/Guard는 매 요청에서 판정한다.
readyz에서 Core 사용자 authority/Compute liveness를 원격 조회하지 않는다. authority 조회 실패면 요청은 안전한 의존성 실패로 차단하며
ready 200으로 이를 우회하지 않는다. Create는 Compute를 제출하지 않으므로 순간 Compute 가용성을 ready의 추가 조건으로 삼지 않는다.
exact pin/build/terms 승인 준비와 실제 Validate/실행 시 지원/가용성·현재 차단 검증은 계속 요구된다.

## 실제 공급 근거와 활성화 gate

| ID | 닫을 증거 | 현재 판정 |
|---|---|---|
| IRT-G01 | 최종 artifact별 실제 build 측정·독립 report·exact record 발행/회수·승인 catalog 원 bytes·보호된 mount/ACL | 기존 installer는 입력 비교까지. 실제 운영 근거 미확인 |
| IRT-G02 | node registry/원 고수위·초기화/seed와 정상 발급 분리·missing/reset/restore fail-closed | 정상 Next 자동 INSERT 제거·missing ErrState 격리 검증. 실제 registry/seed·권한/restore 수용은 미완료 |
| IRT-G03 | 명시 target/history·TR schema/FK/index·legacy pin/원 mapping·권한·backup/단일 writer 인계 | test-only SQL/fixture 성공은 설치/upgrade 증거가 아님 |
| IRT-G04 | 실제 Core issuer/서비스 인증·위임 검증·Member current authority와 owner binding·consumer 오류/trace | callback/서명 실험만 존재. ADR-074 등 미채택 부분을 확대 적용하지 않음 |
| IRT-G05 | role/capability별 config·공유 startup deadline·실패/정리·준비 상태·중단/회수 경로 | Settings 공유·단일 startup/실패 cleanup·listener 수명을 [Import 생성 Main](../../engineering/IMPORT_CREATE_RUNTIME_VERIFICATION.md)에 적용했다. 운영의 중단·회수 수용은 후속 |

G02는 [ADR-0002 T04](../adr/0002-durable-snowflake-allocation.md#t04-후속-source-확인-초기화-gate와-현재-구현)를 따른다.
정상 Next의 기존 row 전용·missing row ErrState와 명시 준비/seed 분리는 [ADR-0006](../adr/0006-explicit-snowflake-state-provisioning.md)·[35번 계약/수용](../architecture/35-snowflake-allocation-lifecycle.md)을 따른다.
[격리 구현/검증](../../engineering/SNOWFLAKE_ALLOCATION_VERIFICATION.md)에서 자동 INSERT 제거·삭제 뒤 재생성 거절·소비자 오류/replay를 확인했다.
유효 과거 값으로의 reset/restore는 별도 권한/상한 검증 조건이다. startup probe 한 번이나 실제 요청과 무관한 Next 호출로 이 조건을 닫지 않는다.
운영 seed table/DDL·배포 준비·runtime 활성화는 이번 구현 범위가 아니다.

## 구현 단위와 아직 실행하지 않은 수용

1. ADR-0006 정상 Next/오류·fixture/소비자 회귀의 격리 구현은 완료했다. SFL별 잔여 검증은 보고서를 따른다.
   실제 target/history 확인·초기화/seed 도구·운영 실행은 여전히 별도다.
2. pin config·명시적 bootstrap 조립의 격리 구현은 완료했다. 네 키·borrowed pool·유한 parent/child·필수 함수/actual build 입력·실패 시 nil capability를 고정했다.
   synthetic 공급/실제 PostgreSQL 시험이며 실제 운영 준비와 구분한다. unused enable flag·Main/route/job 연결은 없다.
3. ADR-0007의 health-only Main 단일 설정/startup·실패 cleanup·bind 전후 확인·drain/join 경계를 구현했다. 실제 검사와 Windows socket 실패는 최신 검증 보고서에서 구분하며 Import route/job은 켜지 않았다.
4. G01~04의 해당 범위 근거/consumer를 확보한 기능만 HTTP/업무 readiness에 연결한다. 무관한 Analysis/모든 Worker 완료를 요구하지 않으며 Worker execution/ACK는 별도 단위다.

| 수용 ID | 기준(현재 실행/잔여 범위는 후속 검증 보고서 참조) |
|---|---|
| IRT-A01 | process env 우선·명시 empty·부분 설정/오류 값 비노출·path/anchor/timeout validation·비사용 role의 무 I/O |
| IRT-A02 | 같은 startup parent 안에서 child deadline·취소/Close와 pool cleanup, 실패 시 listener/신규 admission 준비 미노출 |
| IRT-A03 | 준비 Context 종료 후 요청 사용·snapshot 불변·per-request 파일/Compute 지원 재조회 없음 |
| IRT-A04 | 같은 report라도 실제 배포 build/tuple/terms가 다르면 차단. synthetic/실제 측정과 report 권위를 구분 |
| IRT-A05 | 원 receipt/current Guard·준비 실패 replay-only·원 key UNKNOWN 복구, current 지원 종료를 receipt 손상으로 재분류하지 않음 |
| IRT-A06 | 정상 ID 발급의 missing/reset/고수위/재기동/복원·경합, startup/readiness 무 발급/무 자동 seed |
| IRT-A07 | API/Worker 준비 상태·drain/join·역할별 필요한 의존성, 권위/Guard의 요청 시 재검증 |
| IRT-A08 | 실제 서비스 인증/위임→Core/Go HTTP→DB/Compute consumer. E2E 전 integration sync, Web 포함 시 IncludeWeb |

기존 installer/기술 CI를 IRT-A 전체 수용으로 표시하지 않는다. 실제 승인 공급 부재를 다른 업무의 격리 개발 전체 중단 조건으로 확대하지 않는다.
