# Import pin runtime 연결 설계와 활성화 조건

상태: **installer 이후 runtime 연결 설계·구현 우선안(2026-11-23)**.
[ADR-0005](../adr/0005-protected-import-pin-installation.md)·[34번 installer](../architecture/34-import-pin-installer.md)를 적용할 다음 경계를 구체화한다.
새 env/parser·startup/HTTP·권위·운영을 구현/활성화하거나 Context 보안 초안을 채택한 문서가 아니다.
[source 검토/현재 판정](../../engineering/IMPORT_PIN_RUNTIME_READINESS_REVIEW.md)에서 근거와 미실행을 구분한다.

## 현재 코드와 준비의 의미

현재 bootstrap.Main → config.LoadWithDotEnv → Run/open → pool/Runner → listener/health mux 흐름이다.
pin installer·NewImportCreator는 명시적 root API와 in-process 테스트에서 사용되며 Main에 연결되지 않았다.
API readyz는 DB 기술 Tx 검사이고 Worker는 job 없는 standby/ready 503이다.
installer 성공은 공급 snapshot이 입력 계약을 만족했다는 뜻이다. 권위·business schema·ID 인계·HTTP 준비 완료를 뜻하지 않는다.

| 경계 | 현재 사실 | 활성화 전 필요한 것 |
|---|---|---|
| 공급 | whole Schema/hash/terms·protected exact approval record 비교·local FD/handle 검증 구현 | 실제 승인 catalog/report·승인 발행/회수 권한·mount/ACL·실제 배포 대응 |
| 요청 권위 | Create에 필수 AuthorizeOwner callback, ingress/Member는 실험/후속 계약 | 검증한 서비스/사용자 위임과 현재 Member 판정. raw ownerId·항상 성공 callback 금지 |
| DB | Native Store/receipt를 disposable schema에서 검증 | 실제 target/history·TR 관계·제약/legacy 읽기·최소 권한·인계 절차 |
| ID | durable allocator와 per-node Tx. Next는 없는 state를 (-1,0)으로 INSERT | registry/기존 high-water·정상 발급과 초기화/seed 분리·reset/restore 통제 |
| 프로세스 | health-only runtime·drain/join/pool 수명 구현 | 실제로 제공할 capability의 필수 의존성과 준비 실패/노출 정책 |

DB ping이나 installer 준비를 성공시킨 뒤 위 미충족 경계를 생략해서는 안 된다.
원 receipt 유효성·신규 접수 가능성·후속 실행 가능성·프로세스 가용성은 서로 다른 판단이다.

## config와 신뢰 입력 경계

실제 consumer를 연결하는 다음 config 작업에서는 typed pin 설정을 사용한다. 기존 process env → .env → 기본값 순서,
명시 empty 값 우선·64 KiB dotenv·값을 숨긴 오류를 유지한다. Domain/Application/installer가 직접 getenv/dotenv를 읽지 않는다.
manifest default/policyBindings가 profile 선택을 소유하므로 별도 env로 profile/current/pin JSON을 덮어쓰지 않는다.

아래 이름은 **Go config 구현 후보**이며 현재 Config.Load가 인식하는 키가 아니다. .env.example에 활성 설정으로 넣지 않는다.
실제 코드 단위에서 소비 capability와 함께 이름/조건부 필수·기본값을 고정하고 테스트한다.

| 후보 입력 | 검증/책임 |
|---|---|
| TRADING_REVIEW_IMPORT_PIN_DIRECTORY | normalized absolute local artifact 경로. 실제 읽기/entry/동시 교체 검사는 installer |
| TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE | artifact 밖의 protected record 절대 경로. JSON/env inline 승인 목록 금지 |
| TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256 | 파일 밖의 검토한 anchor. 누락/빈 값·잘못된 형식에 자동 재계산/record 값 fallback 없음 |
| TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT | positive 준비 예산. startup 전체 예산 안의 child deadline이며 Run/attempt/lease timeout과 다름 |

위 값은 한 조합이다. 실제 소비 capability가 요구하면 부분 설정/빈 anchor/가짜 default를 거절한다.
사용하지 않는 role에 pin 파일을 전역 필수로 요구하지 않는다. 경로의 존재만으로 기능을 켜는 암묵 enable도 만들지 않는다.
role별 capability 구성의 구체 API/플래그는 실제 consumer와 함께 정한다. 미사용 enable flag·일반 서비스 registry를 먼저 만들지 않는다.

actual producer/reader/Compute build는 위 후보 문자열과 **별개의 신뢰된 배포 확인 입력**이다.
환경변수의 build SHA 문자열·approval record의 build·candidate evidence를 복사해 actual이라고 이름 붙이는 것만으로 측정이 되지 않는다.
확인 경로/최종 artifact 종류·SHA 대상·플랫폼·배포 대상과의 대응을 명시하고 그 결과를 installer Options.ActualBuilds에 주입한다.
직접 binary 측정과 image digest는 대상이 다르며 서로 대신 비교하지 않는다. Go producer/reader가 같은 배포물이라면 두 역할에 같은 digest를 쓸 수 있다.
실제 Compute image 혼재/교체·dispatch 가능 대상과 현재 차단은 실행 admission의 별도 계약이다.

## 시작·조립·정리 우선안

```text
typed config·역할별 필요한 capability·신뢰 입력 검증
  → 하나의 startup parent Context
  → 필요한 pin snapshot 준비(부모보다 짧거나 같은 유한 child budget)
  → pool/Runner·검증한 schema/ID·실제 authority 의존성 조립
  → tradingrecord root의 NewImportCreator
  → 검증된 ingress의 req/res·C/Q/Result 변환 연결
  → 해당 capability가 준비된 뒤에만 listener/준비 상태 노출
```

이는 목표 연결 순서다. 현재 open 내부의 startup Context는 pool/Runner 조립 뒤 defer cancel되므로,
이미 종료된 그 Context를 이후 pin 준비에 전달하거나 각 단계마다 전체 StartupTimeout을 새로 부여하지 않는다.
같은 parent startup 수명 안으로 필요한 준비를 배치하고 child 예산은 남은 parent deadline에 제한한다.
정확한 전체 timeout 수치는 실제 소비 범위/측정으로 정하며 현재 health-only 기본값 5초를 임의로 변경하지 않는다.

파일 I/O는 business Tx 밖에서 완료한다. snapshot을 준비하기 위해 새 Session·Run·원 request mapping을 만들지 않는다.
startup/readiness 검사에 Snowflake.Next·Create·Compute 실제 업무 제출을 사용하지 않는다.
준비 중 외부 자원은 그 단계가 소유하고 반환 전 Close한다. bootstrap은 pool의 소유자이며 listener 실패·후속 조립 실패에도 pool을 정리한다.
요청 Context는 준비 Context와 별개다. 완료된 resolver는 준비 Context를 보유하지 않으며 기존 수명/Close 구현을 재사용한다.
API 종료는 기존 admission 중단→제한 drain→handler join→pool Close를 유지한다. 미종료 handler보다 pool을 먼저 닫지 않는다.

bootstrap은 모듈 root 공개 API만 호출한다. 자기 internal/composition이 Store/Use Case·안전한 오류를 연결하고
Domain/Application은 검증한 작은 함수/capability만 받는다. 모듈 root를 런타임 service locator로 전달하지 않는다.
Member DB 직접 조회·항상 성공 authorizer·메모리 ID fallback·test schema 자동 생성으로 연결을 성립시키지 않는다.

## 시작 실패·readiness와 원 receipt

다음 표는 ADR-0005를 적용할 **기술 우선안**이다. 새 public 상태/오류/endpoint나 runtime role enum은 추가하지 않는다.

| 상황 | 연결 우선안/유지할 의미 |
|---|---|
| 현재 health-only API 또는 standby Worker | 기존 동작 유지. 사용하지 않는 pin을 요구하거나 기술 ready를 업무 준비 완료로 바꾸지 않음 |
| 해당 role이 신규 Import를 제공하도록 구성됨 | 필수 공급·권위/DB/ID 준비 실패 시 신규 접수 준비 완료로 노출하지 않음 |
| 필수 조립이 startup에서 실패 | listener 전에 안전한 실패/정리하는 방향을 우선. 자동 old-release fallback·가짜 resolver·암묵 receipt-only downgrade 없음 |
| 독립적인 조회/복구 capability를 제공할 필요가 있음 | 실제 consumer/권위/읽기 의존성이 갖춰진 별도 명시 조립으로 설계. 이 문서가 새 mode나 endpoint를 만들지는 않음 |
| 원 known key replay | 현재 authority/parent Guard·원 receipt/읽기 metadata로 판단. current pin/report/binary를 새 유효성 조건으로 붙이지 않음 |
| advisory miss 뒤 공급 준비 실패 | 기존 bounded replay-only fence 확인을 보존. miss rollback·원 오류/UNKNOWN 의미를 유지하며 새 key/ID로 재접수하지 않음 |
| 이미 접수된 실행·배포 회수 | 원 pin/terms와 해당 실행의 현재 지원/차단 계약 적용. static snapshot·readiness가 실행 취소/철회 장치라고 보지 않음 |

startup 실패로 어떤 프로세스가 요청을 받지 못하는 가용성 문제와 원 receipt를 손상/미지원으로 판정하는 문제를 혼동하지 않는다.
현재 runtime에는 업무 readiness gate가 없다. 한 bool로 공급·DB·권위·사용자별 접근 허용·실행 지원을 합치지 않는다.
각 요청의 current authority/Guard를 startup 성공으로 캐시하거나 readiness를 사용자 인증 증거로 사용하지 않는다.
readiness는 원 JSON/경로/승인 기록·token을 외부에 노출하지 않는다. 실제 HTTP 오류/code/trace는 Context 정본과 consumer에서 검증한다.

## 실제 공급 근거와 활성화 gate

| ID | 닫을 증거 | 현재 판정 |
|---|---|---|
| IRT-G01 | 최종 artifact별 실제 build 측정·독립 report·exact record 발행/회수·승인 catalog 원 bytes·보호된 mount/ACL | 기존 installer는 입력 비교까지. 실제 운영 근거 미확인 |
| IRT-G02 | node registry/원 고수위·초기화/seed와 정상 발급 분리·missing/reset/restore fail-closed | 현재 Next의 자동 INSERT가 남아 있음. 운영 설정 확인만으로 닫을 수 없는 코드/수용 조건 |
| IRT-G03 | 명시 target/history·TR schema/FK/index·legacy pin/원 mapping·권한·backup/단일 writer 인계 | test-only SQL/fixture 성공은 설치/upgrade 증거가 아님 |
| IRT-G04 | 실제 Core issuer/서비스 인증·위임 검증·Member current authority와 owner binding·consumer 오류/trace | callback/서명 실험만 존재. ADR-074 등 미채택 부분을 확대 적용하지 않음 |
| IRT-G05 | role/capability별 config·공유 startup deadline·실패/정리·준비 상태·중단/회수 경로 | 위 설계 우선안. runtime/env/HTTP 코드는 아직 없음 |

G02는 [ADR-0002 T04](../adr/0002-durable-snowflake-allocation.md#t04-후속-source-확인-초기화-gate와-현재-구현)를 따른다.
현재 Next는 missing node를 (-1,0)으로 INSERT한 뒤 발급한다. startup에서 row 존재를 한 번 조회하는 것만으로
그 뒤 삭제/reset과 자동 재초기화를 막을 수 없다. node 숫자 유효성 검사나 bootstrap에서 한 번 Next를 호출하는 것도 해결이 아니다.
정상 Next의 기존 row 전용·missing row ErrState와 명시 준비/seed 분리는 후속 [ADR-0006](../adr/0006-explicit-snowflake-state-provisioning.md)·[35번 계약/수용](../architecture/35-snowflake-allocation-lifecycle.md)으로 확정했다. 현재 코드는 아직 자동 INSERT이며, 유효 과거 값으로의 reset/restore는 별도 권한/상한 검증 조건이다.
이 문서가 현재 allocator를 수정하거나 새 seed table/운영 DDL을 승인하지는 않는다.

## 구현 단위와 아직 실행하지 않은 수용

1. **확정한 ADR-0006의 정상 Next/오류·fixture/소비자 회귀 구현**을 우선한다. SFL-A01~08의 명시 범위로 진행하며
   실제 target/history 확인·초기화/seed 도구·운영 실행과 분리한다.
2. pin config·명시적 bootstrap 조립을 격리 구현한다. 후보 key와 소비 capability·실제 build 입력 수명·실패 정책을 그 단위에서 고정한다.
   synthetic 공급/의존성 시험과 실제 운영 준비를 분리하고 unused enable flag·live route는 추가하지 않는다.
3. G01/G03/G04의 실제 근거/consumer를 확보한 범위만 HTTP/readiness에 연결한다. Worker execution/ACK는 별도 기능 단위다.

| 수용 ID | 앞으로 검증할 내용 |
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
