# Import pin local installer

상태: [ADR-0005](../adr/0005-protected-import-pin-installation.md)·[설치 정책](../design/import-pin-installation-policy.md)의
local 파일·보호된 승인 기록 공급을 격리 구현했다. 실제 검증은 [기록](../../engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)을 따른다.
승인 권위/실제 build 측정·배포 권한·HTTP/Worker 활성화를 제공하는 installer는 아니다.

## 공개 조립과 책임

```text
보호된 배포 경로·expected release SHA·별도 actual build 확인 값
  → root.NewInstalledImportPinResolver(유한 Context, Options)
    → internal/composition
      → importpins.LoadInstalledProvider
        → local 파일 open/Close + strict approval record
        → 기존 전체 공급 검증 + exact verifier + whole profile set 확인
  ← 파일/Context를 보유하지 않는 immutable resolver
```

| 위치 | 책임 |
|---|---|
| [root importing.go](../../internal/modules/tradingrecord/importing.go) | ImportPinInstallationOptions와 NewInstalledImportPinResolver. 상세 Adapter를 외부에 노출하지 않음 |
| [composition](../../internal/modules/tradingrecord/internal/composition/import_supply.go) | primitive 입력을 연결하고 기존 resolver와 같은 안전한 오류 분류 적용 |
| [installer.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/installer.go) | Context/경로·anchor/build 형식, approval 읽기, 최대 35 entry 확인, 전체 provider·승인 집합 검증, 최종 Close |
| [approval.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/approval.go) | strict decode·외부 anchor/build 대조·exact tuple·중복/미사용 승인 거절 |
| [local_files.go](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/local_files.go) | 정규화된 절대 경로·approval 분리, count/byte 제한, 제한+1 읽기/Close |
| [Linux](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/local_files_linux.go)·[Windows](../../internal/modules/tradingrecord/internal/adapter/outbound/importpins/local_files_windows.go) | 실제 retained FD/handle 기준 단일 요소 열기·no-follow/type 검사 |

기존 importpins package에 공급/승인/OS 접근별 파일로 묶었다. private installationDirectory는 이 concrete Adapter의 실제 소비 능력만 표현한다.
계층별 module.go·operation별 wiring·공유 수요 없는 platform filesystem 프레임워크를 추가하지 않았다.
기존 Application·Store·Tx·SQL·공개 API DTO/hash/vector는 바꾸지 않았다.

## 파일과 자원

artifact는 flat 절대 경로이며 SHA.json 파일 1~34개만 허용한다. 디렉터리 목록은 최대 35 entry까지만 받는다.
filename·checksum·전체 참조 closure와 기존 2 MiB/역할별 예산은 [33번 provider](33-import-pin-provider.md)가 검사한다.
approval file은 artifact 디렉터리 밖의 절대 경로다. root/component의 link/reparse를 거절하며 request 경로/URL을 받지 않는다.
지원하지 않는 OS는 일반 Open으로 fallback하지 않고 준비를 거절한다.

Linux는 `/`부터 각 디렉터리를 retained FD에 상대적으로 열고 O_NOFOLLOW/O_DIRECTORY/CLOEXEC를 적용한다.
최종 파일은 openat의 O_NOFOLLOW/O_NONBLOCK 뒤 fstat로 regular 여부를 검사한다. FIFO를 일반 blocking read로 열지 않는다.
Windows는 local drive root에서 시작해 단일 component를 parent handle에 상대적인 NtCreateFile/FILE_OPEN_REPARSE_POINT로 연다.
열린 handle의 reparse/directory/file type을 검사한다. ancestor와 final component 모두 같은 규칙을 적용한다.
UNC/직접 device 경로·remote drive는 거절한다. 경로 이름이 교체돼도 보유한 FD/handle을 기준으로 접근한다.

Windows SDK는 [공식 x/sys v0.41.0 source](https://github.com/golang/sys/tree/v0.41.0/windows)를 고정했다.
[NtCreateFile](https://learn.microsoft.com/en-us/windows/win32/api/winternl/nf-winternl-ntcreatefile)의 relative handle/옵션을 사용하며
unsafe는 OBJECT_ATTRIBUTES의 SDK Length 산정에만 사용한다. Go internal package를 import하지 않는다.
단순 Lstat/prefix 비교를 경합 방어로 간주하지 않으며 os.Root의 in-root symlink 허용과 이 정책의 전체 link 거절을 구분한다.

이 코드는 ACL·read-only mount·hard-link alias·관리자 mount 변경·독립 승인 절차를 입증하지 않는다.
서비스 계정의 쓰기 권한 제거와 공급 경로 보호는 실제 배포 검증 조건이다. local처럼 보이는 remote mount도 배포에서 확인한다.
Context는 유한 deadline이 필수이며 단계/Read 전후·최종 Close 뒤에 취소를 확인한다.
일반 OS I/O가 Context만으로 선점 취소된다고 주장하거나 강제 timeout용 goroutine을 남기지 않는다.
모든 자원은 반환 전에 정리하며 Close 실패/취소도 nil provider/resolver로 처리한다.

## 승인 기록과 exact 비교

[approval record V1 Schema](../design/import-pin-approval-v1.schema.json)를 추가했다. 네 artifact Schema와 같은 generator가
총 다섯 Schema의 정적 Go 데이터를 생성한다. runtime Python/네트워크 Schema 로딩은 없다.
기존 네 artifact Schema와 원 fixture bytes는 유지했다.

approval은 최대 256 KiB·depth 4·bindings 1~16개다. byte/depth/개수·strict UTF-8/중복/case alias/unknown/literal version·surrogate를
기존 strict validator와 Schema로 검사한다. 원 pin은 기존 Native identity/hash·policy/decoded pin 예산을 다시 검증한다.
외부 expected release SHA 및 **별도로 확인한 actual builds**와 record의 승인 값을 비교한다.
profileID/dataPolicyVersion 중복, candidate와 다른 tuple, 중복 candidate, 사용되지 않은 추가 승인 항목을 거절한다.

비교 대상은 profile·다섯 policy·VersionSetJSON 문자열 원문·terms ID/SHA·build 세 값·report SHA 전체다.
동등한 JCS hash를 이유로 다른 원 pin 문자열을 허용하지 않는다. 같은 terms version이어도 actual descriptor가 바뀌면
SHA/원 approval tuple이 달라져 거절한다. 모든 profile을 검증한 뒤 승인 집합이 정확히 일치해야 반환한다.
runtime은 report 원문을 읽거나 실행하지 않는다. approvalID의 과거 재사용/리뷰 근거·발행 권한은 외부 audit 책임이다.

## 기존 Create와 다음 연결

반환 resolver를 기존 ImportCreationOptions.ResolvePins에 전달할 수 있다. 준비는 DB Tx 밖에서 끝나며
기존 Create가 선택한 원 pin/Origin/archive를 같은 Tx에 저장한다. 원 receipt는 현재 공급을 다시 열지 않는다.
기존 callback 기반 NewImportPinResolver도 유지하며 두 factory는 안전한 오류 번역만 공유한다.

installer는 env를 읽거나 role을 시작하지 않는다. [runtime 연결 설계/IRT gate](../design/import-pin-runtime-integration.md)는 config 후보·startup/readiness·권위/DB/ID를 구체화한 후속 우선안이다. 해당 parser·runtime/HTTP/job 코드는 아직 없다.
실제 승인 release/catalog·독립 report·실행물 측정·보호된 배포/회수·DB/legacy/운영 수용도 별도로 남아 있다.
