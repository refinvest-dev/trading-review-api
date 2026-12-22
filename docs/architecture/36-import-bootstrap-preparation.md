# Import pin 설정과 명시 bootstrap 준비

상태: 2026-11-23 **격리 구현**. [runtime 설계/IRT gate](../design/import-pin-runtime-integration.md)를 일부 구현했다.
[검증 기록](../../engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)은 실제 검사와 아직 남은 Main/운영 연결을 구분한다.
새 업무 HTTP/Worker·배포 모드·승인 측정/발행·DB 인계의 완료를 뜻하지 않는다.
프로세스에 연결할 때는 [ADR-0007](../adr/0007-capability-startup-and-activation.md)의 단일 설정/예산·소유 cleanup·미공개 실패·readiness 정책을 따른다.
이 문서의 개별 준비 구간과 [후속 Main 기술 수명 구현](../../engineering/STARTUP_LIFECYCLE_VERIFICATION.md)을 구분한다. 같은 startup은 config.ReadSettings를 한 번 읽고 Runtime/ImportPins accessor를 공유한다.

## 호출과 소유권

```text
명시 Import 소비자의 startup parent(유한 deadline)
  → 전용 config.ImportPins 로딩/검증
  → bootstrap.PrepareImportCreator(borrowed pool/Runner, pin config, 필수 의존성)
       → parent보다 길지 않은 pin child budget
       → importing.NewInstalledPinResolver(파일 검증/Close, 불변 snapshot)
       → importing.NewCreator(실행하지 않고 함수 연결)
  → Create 함수 반환
요청 Context + Command → Create → 원래 authority/Guard·업무 Tx·receipt
```

[bootstrap/importing.go](../../internal/bootstrap/importing.go)는 기능 package `tradingrecord/importing`과 공개 contract만 참조한다.
공개 조립 → 자기 internal의 Application/Adapter 방향은 [ADR-0008](../adr/0008-feature-packages-within-a-module.md)을 따른다.
NewOwnerQueries와 같이 이미 생성된 pool/Runner를 **빌려 쓰는 조립 함수**이며 pool을 열거나 닫지 않는다.
실패 시에도 pool 소유권을 가져오지 않는다. 생성한 프로세스 호출자가 실패 cleanup과 요청 join 뒤 최종 Close를 책임진다.

현재 Main은 health-only 경로를 유지하며 prepareRuntime이 pool/health handler·listener bind/확인을 하나의 parent로 준비한다.
open은 parent를 새로 만들거나 취소하지 않는다. PrepareImportCreator의 실제 Main 등록과 업무 handler/readiness 연결은 후속이다.
함수 성공은 capability 조립 성공이며 실제 pool/DB schema·권위/ID 운영 안전성·제품 readiness를 인증하는 probe가 아니다.

## 설정 계약

[config/importpins.go](../../internal/platform/config/importpins.go)의 LoadImportPins(lookup) 또는
LoadImportPinsWithDotEnv(path, lookup)를 **해당 capability를 조립하는 호출자**가 선택한다.
runtime Config.Load/LoadWithDotEnv는 아래 키를 소비하지 않는다. 파일 경로나 키 존재만으로 기능이 켜지지 않는다.

| 키 | 확정 규칙 |
|---|---|
| TRADING_REVIEW_IMPORT_PIN_DIRECTORY | normalized absolute local 경로. 상대/비정규/NUL·UNC/device 형식 거절 |
| TRADING_REVIEW_IMPORT_PIN_APPROVAL_FILE | 같은 경로 형식. artifact root 밖인지·실제 entry/handle·보호 접근은 installer 검사 |
| TRADING_REVIEW_IMPORT_PIN_EXPECTED_RELEASE_SHA256 | 외부에서 검토한 lowercase 64 hex anchor. record/파일 값으로 자동 보완·재계산하지 않음 |
| TRADING_REVIEW_IMPORT_PIN_PREPARE_TIMEOUT | 명시 positive duration. 기본값 없음, parent의 남은 시간으로 제한되는 준비 예산 |

네 입력은 모두 필수다. 누락·명시 empty/blank·부분 설정·잘못된 형식에 zero config와 안전한 오류를 반환한다.
이 로더는 파일 존재/승인을 조회하지 않는다. static config 검증과 실제 설치 검증은 서로 다른 경계다.
LoadImportPinsWithDotEnv는 runtime과 동일한 private dotenv lookup 조합을 재사용한다. process 값(빈 값 포함) → 파일 값이며
파일 부재만 선택적으로 허용한다. malformed/읽기/64 KiB 제한 오류는 기존 규칙대로 거절하고 process 환경을 수정하지 않는다.
pin 입력에는 기본값이 없으므로 모든 입력이 없으면 빈 승인으로 기동되는 대신 명시 소비자의 설정 오류다.

오류는 key/안전한 분류만 포함하고 private path·digest·raw I/O 원인은 숨긴다. ImportPins.LogValue도 이 값들을 출력하지 않는다.
보호 mount/ACL·symlink/동시 교체 안전성은 문자열 검사만으로 증명하지 않고 [installer](34-import-pin-installer.md)를 따른다.
기존 .env와 .env.example은 보존했다. health-only binary에 이 키들을 설정한 사실만으로 준비 함수를 실행하지 않는다.

## 필수 의존성과 신뢰

ImportCreationOptions에는 ActualBuilds, NextID, Now, AuthorizeOwner, ReplayProbeTimeout만 둔다.
ResolvePins를 임의 override하는 옵션·허용 authorizer·메모리 ID fallback·공급 실패의 자동 구버전/receipt-only mode는 추가하지 않았다.
실제 NextID/Now/AuthorizeOwner 함수와 양수 replay budget이 없으면 파일 준비 전에 안전하게 실패한다.
이 함수들은 조립할 때 실행하지 않으며 각 요청에서 기존 Application이 호출한다.

ActualBuilds는 producer/reader/Compute의 **독립적인 배포 확인 결과**로 명시 주입한다. 환경/approval record에서 복사해 actual이라고
이름 붙이는 것은 측정이 아니다. installer가 보호된 승인 record와 exact tuple을 비교하지만 이 함수가 실행물/image를 직접 측정하거나
승인 report를 생성하지는 않는다. 통합 테스트의 값/승인 record는 synthetic fixture다.

## Context·실패·자원 수명

nil/unbounded startup parent는 Unavailable, 취소/만료된 parent는 기존 context 오류로 실패한다.
준비는 context.WithTimeout(parent, pins.PrepareTimeout)을 사용해 남은 parent보다 오래 예산을 늘리지 않는다.
child는 반환 전에 cancel하며 반환한 Create 함수가 그 Context나 열린 파일 handle을 보유하지 않는다.
각 요청은 자기 Context를 제공한다. 준비 timeout·HTTP 요청 timeout·Run/attempt deadline은 서로 다르다.

파일 준비 실패는 root의 안전한 오류와 nil capability를 반환한다. 조립 뒤 child 만료도 확인한다.
installer는 파일/디렉터리 자원을 닫으며 빌린 pool/Runner는 보존한다. 함수는 listener/worker goroutine·migration·ID 발급·Session/claim을 만들지 않는다.
Context timeout은 임의 파일시스템 syscall의 강제 중단/하드 실시간 보장이 아니다. 지원 local 접근과 기존 installer의 제한/Close 조건을 유지한다.

## 명시 호출 예

아래는 **동일 startup의 pool/Runner와 이미 읽은 Settings를 받는 조립 구간**이다. 실제 Main의 Import 등록 코드는 아니다.
상위 호출자는 config.ReadSettings를 한 번 읽고 Settings.Runtime으로 runtime 설정을 확정한 뒤 같은 유한 parent에서 pool을 생성한다.
이 구간 실패 시 pool 소유자가 정리하며 성공 뒤에는 요청 join 후 닫는다. PrepareImportCreator는 빌린 pool을 닫지 않는다.

```go
// settings는 초기화 시 한 번 읽은 값, startup은 pool 준비에도 사용한 유한 parent다.
pins, err := settings.ImportPins()
if err != nil {
    return err
}

create, err := bootstrap.PrepareImportCreator(startup, pool, runner, pins,
    bootstrap.ImportCreationOptions{
        ActualBuilds:       measuredBuilds,
        NextID:             allocator.Next,
        Now:                clock,
        AuthorizeOwner:     verifiedAuthority,
        ReplayProbeTimeout: replayProbeTimeout,
    })
if err != nil {
    return err
}
// create는 별도 요청 Context와 Command를 받는다. 여기서 실행/HTTP mount하지 않는다.
```

이 예의 변수들은 호출자가 소유한 명시 입력이다. 실제 측정/권위·ID 준비가 필요하며 이 예를 실행 가능한 운영 승인으로 해석하지 않는다.

## 수용과 후속

실제 파일→전용 .env/process override→bootstrap/root→PostgreSQL Create/receipt·Guard 경로와
설정/의존성/승인/build/context 실패·borrowed pool 보존을 [검증 기록](../../engineering/IMPORT_PIN_BOOTSTRAP_VERIFICATION.md)에 연결한다.
[IRT-G01~05](../design/import-pin-runtime-integration.md)의 실제 공급 승인/build 측정·권위·DB/ID 인계와 Import의 Main/업무 handler/readiness 연결은 남아 있다.
원 receipt는 준비 당시 성공한 snapshot/파일 경로를 매번 확인하는 계약이 아니다. 준비된 capability의 요청은 현재 authority/Guard와 원 receipt를 따른다.
새 프로세스의 필수 준비 실패로 capability 자체가 없는 가용성 문제를 원 receipt 손상/무효 판정과 혼동하지 않는다.
