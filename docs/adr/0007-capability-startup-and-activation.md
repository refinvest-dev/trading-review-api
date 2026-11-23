# ADR-0007 — 기능별 startup·자원 수명과 운영 활성화

상태: **Go 기술 정책 채택(2026-11-23)**. 사용자 재논의·정책 확정 요청에 따른다.
[ADR-0004 조립](0004-explicit-module-composition.md)·[ADR-0005 승인 공급](0005-protected-import-pin-installation.md)·
[ADR-0006 ID 준비](0006-explicit-snowflake-state-provisioning.md)를 프로세스 연결에 적용한다.
후속 [health-only Main 설정/startup/listener·cleanup 구현](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)은 명시 범위에서 적용했다. 실제 업무 capability/readiness·운영 활성화 수용은 별도다.
Context ADR-072의 서비스/소유권 경계를 유지하며 ADR-074 등 미채택 보안/wire 초안을 일괄 채택하지 않는다.

## 문제와 재검토

[현재 명시 준비](../architecture/36-import-bootstrap-preparation.md)는 유한 parent와 빌린 pool/Runner로 pin snapshot과 Create 함수를 조립한다.
정책 채택 당시 Main은 health-only이고 open의 startup Context가 pool/Runner 생성 후 취소됐다. 후속 구현은 parent 소유권을 prepareRuntime으로 옮겨 health handler와 listener bind 후 확인까지 같은 예산을 적용했다.
종료된 Context 재사용·단계마다 timeout 재시작·준비 함수와 pool 소유자의 cleanup 혼동을 막아야 한다.
installer 성공이나 기술 ready 200을 실제 승인/build·현재 사용자 권위·DB/ID 인계의 증거로 사용해서도 안 된다.

재검토 결과 readiness와 요청 권한 판정을 구분하고, Compute를 제출하지 않는 Create의 준비에 원격 Compute liveness를 추가하지 않는다.
단, exact pin/build/terms에 대한 승인 근거는 기존 공급 정책대로 필요하다. 이 둘은 서로 다른 조건이다.

## 결정

| ID | 확정 정책 |
|---|---|
| RTA-P01 | 제공 기능은 bootstrap의 명시 조립으로 선택한다. pin key/파일 존재·일반 생성자 호출로 route/job를 켜지 않는다. 소비자 없는 enable flag·일반 DI registry를 만들지 않는다 |
| RTA-P02 | 실제 Main 통합 시 한 번 읽은 설정 입력에서 필요한 typed config를 확정한다. process 우선·명시 empty·부분 설정 오류를 보존하며 준비/요청 중 env·.env를 재조회하거나 hot reload하지 않는다 |
| RTA-P03 | 설정 검증 뒤 자원 준비 전체에 하나의 유한 startup parent를 둔다. pool 연결·필수 기술 의존성 준비·pin 준비·module/handler 조립·listener 공개 전 확인을 같은 예산에 넣고 child는 남은 parent보다 길지 않게 한다 |
| RTA-P04 | 프로세스 bootstrap이 자신이 만든 pool/공유 자원을 소유한다. 모듈/PrepareImportCreator는 빌린 pool/Runner를 닫지 않고 installer는 준비 파일을 반환 전 닫는다. 실패 시 이미 소유한 자원만 역순 정리한다 |
| RTA-P05 | 명시 기능의 필수 준비 실패·취소/만료에는 listener/신규 claim을 공개하기 전에 안전하게 시작 실패한다. 부분 capability·가짜 권위/ID·자동 이전 공급/receipt-only mode로 성공 처리하지 않는다 |
| RTA-P06 | startup/request/장기 Run/attempt/lease·독립 cleanup budget은 구분한다. 요청은 startup Context를 보유하지 않고 정상 종료는 신규 admission 중단→drain/join→공유 자원 Close다. 미종료 handler의 pool을 먼저 닫지 않는 기존 ErrUndrained 경계를 유지한다 |
| RTA-P07 | 초기 readiness는 명시 등록된 필수 capability 준비 완료·bounded 기술 DB probe·비draining을 나타낸다. 사용자별 authority/소유권/Guard는 요청에서 검증한다. liveness/readyz가 사용자 접근 허용·전체 외부 경로 성공의 증거는 아니다 |
| RTA-P08 | Create readiness마다 Core 사용자 authority나 Compute liveness를 원격 조회하지 않는다. 요청 시 authority 장애는 안전한 의존성 실패로 차단한다. Compute 지원/가용성·현재 실행 차단은 해당 Validate/실행 admission 계약에서 검증한다 |
| RTA-P09 | 실제 배포 build identity·exact 조합 support report·approval record를 분리한다. 독립 배포 확인 결과를 ActualBuilds로 주입하며 승인 파일 값·source commit·semantic digest를 actual 측정으로 복사하지 않는다 |
| RTA-P10 | 실제 기능 활성화는 해당 범위의 공급/build·채택된 인증/wire·DB/history/ID·단일 writer 인계와 수용 증거를 요구한다. 기술 수명/격리 구현과 실제 HTTP/Worker 활성화를 별도 작업 단위로 검증한다 |

RTA-P02는 현재 두 독립 loader를 호출하면 자동으로 하나의 startup snapshot이 된다는 뜻이 아니다.
후속 구현의 config.ReadSettings가 지원 입력을 한 번 고정하며 Main은 Settings.Runtime을 사용한다. 같은 Settings.ImportPins로 준비하는 통합 시험도 수행했다. 호환 wrapper를 각각 호출하면 여전히 독립 snapshot이므로 공유 설정을 사용한다.
기존 bounded-size dotenv 파싱은 설정 단계다. Context로 임의 filesystem syscall을 강제 종료하는 새 보장을 추가하지 않는다.
listener 생성 전후에도 parent 취소/만료를 확인하고 공개 전에 실패하면 소유 listener/pool을 정리한다.
Go에서 임의 goroutine/syscall의 하드 실시간 중단을 보장한다고 해석하지 않는다.

## 목표 시작·실패·종료

```text
설정 입력 한 번 선택·필요 typed config 검증
 → 유한 startup parent
 → pool/Runner·필수 기술 의존성 준비
 → pin child 준비·module/handler 조립
 → parent/필수 준비 확인
 → listener 공개·요청 수락(Worker는 실제 등록 job만 시작)

준비 실패 → 부분 capability 미공개·소유 자원 역순 정리·시작 실패
정상 종료 → 신규 요청/claim 중단 → bounded drain/join → pool 등 Close
```

독립적인 준비 단계의 세부 순서는 실제 자원 의존에 맞출 수 있다. 모든 단계에 StartupTimeout 전체를 다시 부여하지 않는다.
bootstrap은 모듈 root 공개 API만 사용하고 업무 orchestration·권한 판단·SQL은 각 계층에 남긴다.
도구·hook framework·계층별 module.go를 선제 도입하지 않는다. root/함수 주입과 기능별 파일 기준을 유지한다.
준비에 ID 발급·Create·migration·Compute 실제 업무 제출을 probe로 사용하지 않는다.
실패/cleanup은 기존 안전한 오류·로그 계약으로 관측하고 private 경로/승인 원문/credential·raw driver 원인을 노출하지 않는다.

## readiness와 실제 요청

현재 health-only API의 DB 기술 ready와 job 없는 Worker의 ready 503은 그대로다.
실제 기능을 등록할 때 준비 상태를 추가하며 현재 코드를 이미 바꿨다고 보지 않는다.
초기 업무 ready는 local 필수 조립과 bounded DB 기술 probe를 확인한다. authority/Compute에 대한 새 health endpoint나
원격 probe chain은 요구하지 않는다. 따라서 ready 200이어도 해당 요청의 authority 호출이 실패하면 요청은 안전하게 거절된다.
현재 권위 결과를 startup 성공/ready 상태로 캐시하거나 개별 사용자 거절 때문에 process liveness를 실패시키지 않는다.

Create는 승인 snapshot을 Session에 고정하며 Compute를 제출하지 않는다. 승인된 pin/support 확인은 준비 조건이지만
원격 Compute의 순간 가용성을 Create ready의 추가 필수 조건으로 만들지 않는다.
실행 시에는 실제 dispatch 대상의 지원/가용성·배포 혼재/회수 상태를 별도 확인해야 하며 static 준비 성공으로 대신하지 않는다.
원 receipt replay는 현재 authority/Guard와 원 binding을 따른다. 새 프로세스 준비 실패로 요청을 받을 수 없는 가용성과
원 receipt 손상/지원 종료 판정은 구분한다. 자동 receipt-only 프로세스를 새로 만들지 않는다.

## 활성화 증거와 소유권

| 범위 | 활성화 전에 확인할 것 | 이번 결정의 경계 |
|---|---|---|
| 공급/build | 실제 최종 실행물·배포 대상 대응, exact pin/terms/support 실행·검토, 보호된 승인/anchor·mount/권한 | ADR-0005의 독립 근거를 적용. 운영 승인 발행·실행물 측정은 미실행 |
| 서비스/사용자 | Core 서비스 인증과 서명된 사용자 위임, 채택된 current authority 계약/구현·오류/trace/consumer 수용 | Context ADR-072 경계를 적용. token/header/TTL/키/철회/Member 상세 DRAFT는 일괄 채택하지 않음 |
| 소유권/Guard | 검증된 actor를 받아 Go TradingRecord가 Account/Book 소속과 현재 Guard를 요청마다 검증 | raw ownerId나 startup 성공을 인증으로 쓰지 않음. Go의 Member table 직접 조회로 우회하지 않음 |
| DB/ID | 실제 대상/history·TR 관계/legacy ID·FK/receipt/pin, 권한·node registry/high-water·명시 준비/seed·복구 | 같은 PostgreSQL/TR만 Go 소유라는 경계 유지. migration authority 대안/번호·role/node 값은 이 ADR에서 선택/실행하지 않음 |
| writer/인계 | Core TR 업무 쓰기·Worker 중단, 진행 중 작업/UNKNOWN/ACK 인계·복구. Core 경유 운영의 인증/Member/중계는 가동 | Core 전체 영구 중단이나 dual-write를 새로 요구하지 않음. 운영 중단/DB 변경을 수행한 기록 아님 |

근거는 **활성화할 기능과 데이터 범위**에 맞춰 확보한다. 신규 Create 활성화 전에 무관한 Analysis/삭제/모든 Worker 구현까지
완료하도록 확대하지 않는다. 반대로 관련 DB/ID/권위·원 데이터 보존 조건은 기능이 작다는 이유로 생략하지 않는다.
Core/Gateway 공개 인증·wire 의미는 Context 정본에서 확정하며 Go 기술 ADR이 제품 정본을 대체하지 않는다.

배포 증거에는 binary/image 등 측정 대상·알고리즘·플랫폼/배포 대응·검증한 정확 tuple을 기록한다.
실제 배포 방식에 따라 측정 대상을 확정하고 binary SHA와 image digest를 서로 같은 대상으로 비교하지 않는다.
Python interpreter hash만으로 실제 Compute 코드/의존성 실행물의 동일성이 증명된다고 보지 않는다.
Go API/Worker가 서로 다른 실행물이면 같은 source라는 이유로 동일 build라고 처리하지 않는다.
실제 report/승인 발행 절차는 ADR-0005를 따르며 새 runtime report parser·hash field/schema를 추가하지 않는다.

## 결정 시점과 수용 계획

| 지금 확정한 것 | 구현/대상 환경에서 확정·검증할 것 |
|---|---|
| 책임·단일 startup 예산·실패와 종료 순서·readiness 의미 | 구체 함수 분리/같은 설정 snapshot·listener 실패/취소·pool 정리·drain/join 실제 테스트 |
| 독립 build/report/approval·필수 근거의 종류 | 실제 artifact/digest·승인자/발행 경로·지원 catalog/terms·측정/report 결과 |
| 서비스/사용자와 Go 소유권의 경계 | Context 보안/wire 상세 채택과 실제 issuer/검증자/authority·HTTP consumer |
| 관련 DB/ID·단일 writer 인계 증거 | 실제 target/history/migration authority·role/node/seed·backup/restore와 전환 리허설 |

수치/운영값을 임의 default로 채우지 않고 실제 소비/측정에 맞춰 고정한다. 기존 health-only StartupTimeout 5초를 정책 채택만으로 바꾸지 않는다.
수용은 [기존 IRT-A01~08](../design/import-pin-runtime-integration.md)을 유지하고 RTA-P02/03/04/05의
단일 설정/parent·소유 cleanup·미공개 실패 및 RTA-P07/08의 readiness/요청 분리를 해당 구현에서 연결한다.
정책 문서/PR merge·기존 격리 CI를 Main/운영 수용으로 해석하지 않는다. [정책 검토/미실행](../../engineering/RUNTIME_ACTIVATION_POLICY_REVIEW.md)을 따른다.
