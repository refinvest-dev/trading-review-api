# Import pin 설치·지원 승인 정책

상태: **ADR-0005 채택 정책(2026-11-22)**. [ADR](../adr/0005-protected-import-pin-installation.md)의 실제 파일 공급과
승인 입력·검증 실패·다음 구현 범위를 정의한다. 기존 [공급 V1](import-pin-supply-contract.md)·[release 신뢰](import-pin-release-verification.md)·
[불변 provider](../architecture/33-import-pin-provider.md)를 변경하지 않는다. 후속 [local installer 격리 구현](../architecture/34-import-pin-installer.md)과 [IPI별 실제 검증](../../engineering/IMPORT_PIN_INSTALLER_VERIFICATION.md)을 수행했다. 실제 승인 공급/운영 수용은 남아 있다.

## 공급 단위와 파일 경계

```text
배포 전: actual terms + pin/policy + 최종 build 측정 + 독립 실행/검토
          → support report → evidence → manifest → release
          → 별도 권한 경로로 exact approval record 발행

신뢰된 조립: artifact 디렉터리 + 별도 approval record + expected release SHA
             + 독립적으로 확인한 actual build bindings + 유한 Context
          → installer → 기존 importing.NewPinResolver → immutable ResolvePins
```

artifact 디렉터리는 확정된 절대 경로의 **flat 디렉터리 하나**다. 내부 파일명은 정확히 `<lowercase SHA-256>.json`이며
각 원 bytes의 checksum과 파일명 SHA가 같아야 한다. 파일은 기존 1~34개/2 MiB·역할별 예산을 따른다.
directory enumeration도 최대 허용 개수+1 entry까지만 소비해 초과를 거절하며 무제한 정렬/재귀 탐색하지 않는다.
manifest/evidence/terms/release 이외의 파일·하위 디렉터리·임시 파일을 이 디렉터리에 섞지 않는다.
provider가 전체 closure를 확인하므로 누락/미참조 artifact를 허용하지 않는다.
report·승인 기록·README·배포 audit는 별도 위치에 보관한다.

installer는 고정 SHA key만 filename으로 변환한다. request의 경로/URL·절대 child 경로·`..`·separator·별칭을 받지 않는다.
root와 entry에 symlink/reparse 우회가 없고 열린 대상이 regular file인지 확인한다. 지원 대상은 초기 Linux/Windows의 local file이다.
네트워크 share/UNC·device·pipe/socket·archive 가상 FS는 초기 지원 범위가 아니다. 로컬 경로처럼 보이는 원격 mount까지
문자열 검사로 판별했다고 주장하지 않으며 실제 mount/권한은 배포에서 확인한다.

root confinement은 **open 시점**에 유지해야 한다. `filepath.Clean`·문자열 prefix·사전 Lstat만으로 TOCTOU를 막았다고 표시하지 않는다.
Go [os.Root 공식 설명](https://go.dev/blog/osroot)을 기준으로 root-bound API 또는 동등한 검증 경로를 사용한다.
os.Root는 root 안에 머무는 symlink를 허용하므로 이 정책의 link 거절까지 자동으로 충족하는 것은 아니다.
또한 mount/hard-link 기반 수정 방어·read-only 배포 권한을 증명하는 API가 아니다.
link/reparse·special file 검사와 race 방어를 지원 OS에서 확인하기 전 일반 Open으로 조용히 대체하지 않는다.

installer는 파일 생성/복사·chmod·다운로드·압축 해제·cleanup/purge를 수행하지 않는다.
배포 도구가 별도 디렉터리를 준비하고 권한을 설치하며, 서비스 계정은 artifact·approval record·anchor를 수정할 권한을 갖지 않는다.
권한/소유자 판단은 OS별 배포 검사로 확인한다. 원 bytes hash가 맞거나 POSIX write bit가 없다는 사실만으로
Windows ACL·mount/상위 디렉터리 보호·동시 교체 권한까지 검증했다고 해석하지 않는다.

## 보호된 승인 기록

runtime은 보고서 원문을 해석하지 않고 보호된 **approval record V1**을 읽어 작은 exact verifier를 만든다.
이는 새로운 제품 API/DB registry가 아니라 배포 조립 전용 파일이다. artifact 디렉터리와 분리된 보호 경로에서 읽는다.
파일이 스스로 제공하는 SHA/`approved` bool은 그 파일의 권위를 입증하지 않는다. 발행/수정 권한과 감사 근거가 외부 신뢰의 출발점이다.

V1의 필수 필드와 의미를 다음으로 고정한다. [JSON Schema V1](import-pin-approval-v1.schema.json)과 [strict decoder](../../internal/modules/tradingrecord/importing/internal/adapter/importpins/approval.go)를 이 표에 맞춰 격리 구현했다.

| 필드 | 내용 |
|---|---|
| schemaVersion | 숫자 literal `1` |
| approvalID | `[A-Za-z0-9][A-Za-z0-9._-]*`, 1~100자 불변 audit 식별자. 수정 승인에는 새 ID를 발급하고 이전 결정을 재작성하지 않음 |
| expectedReleaseSha256 | 검토한 release 원 bytes의 64자리 lowercase SHA |
| buildBindings | 기존 evidence와 같은 producerArtifactSha256·readerArtifactSha256·computeArtifactSha256 세 digest |
| approvedBindings | 1~16개. 각 원소는 profileID·policy·versionSetJSON·termsSnapshot·supportReportSha256 |

각 binding의 policy는 기존 다섯 필드(dataPolicyVersion·retentionPolicy·maskingPolicyVersion·evidenceRetention·deletionPolicyVersion)다.
termsSnapshot은 기존 snapshotID/sha256이며 profile/terms ID·policy·pin의 문자/불변성 제한은 V1 공급 계약을 재사용한다.
versionSetJSON은 decoded 문자열 원문을 exact 비교한다. JCS 의미가 같다는 이유로 서로 다른 원 pin을 승인 tuple로 치환하지 않는다.
모든 binding은 상위 buildBindings를 사용하며 provider가 전달하는 [PinSupportBinding](../../internal/modules/tradingrecord/contract/importcreate/pin_supply.go)의
모든 값과 정확히 일치해야 한다. 원소별 build override·wildcard·subset·default 승인·report SHA만의 비교는 허용하지 않는다.
profileID/dataPolicyVersion 중복을 거절하고 release의 전체 profile과 승인 binding 집합이 정확히 같아야 한다.
같은 report가 복수 tuple을 입증한 경우 report SHA 공유는 가능하지만 각 tuple의 실제 근거가 있어야 한다.
approvalID의 과거 재사용/변조 금지는 발행 audit에서 관리한다. 단일 파일 decoder가 이전 발행 이력까지 검증한다고 주장하지 않는다.

승인 기록 원문은 최대 **262144 bytes(256 KiB)**, container depth **4**, bindings **1~16개**로 고정한다.
UTF-8/BOM/중복 decoded key/case alias/unknown field/lone surrogate/trailing JSON/literal version을 strict 검사한다.
각 decoded pin은 기존 32 KiB/depth 3/terms map 예산을 별도로 적용한다. entry 수 한도가 전체 byte 한도를 대체하지 않는다.
제한+1 읽기·Close 후 검증하고 runtime에 mutable map·reader·원 Context를 남기지 않는다.
이 파일은 공급 artifact 34개/2 MiB 합계 밖의 별도 bounded 신뢰 입력이다. 실제 heap/지연의 측정 상한을 뜻하지 않는다.

외부 조립이 전달한 expected release SHA와 record의 값은 같아야 한다. 한쪽을 다른 쪽으로 덮어쓰거나 재계산해 승인하지 않는다.
record의 build는 **승인한** 실행물이며 실제 배포물의 측정 결과가 아니다. 별도 신뢰 경로가 확인한 actual builds와 정확히 대조한다.
candidate/evidence에서 actual builds를 복사하거나 승인 record와 같은 파일에서 읽은 주장만으로 실제 배포 대응을 확인했다고 표시하지 않는다.
approved binding의 hash/terms 결속은 기존 provider도 검증한다. 승인 파일을 가졌다는 이유로 공급 파일 검사를 생략하지 않는다.

## 독립 report와 실제 build 근거

보고서 생성은 검증 실행 경로, 승인 기록 발행은 배포 승인 권한을 가진 담당자 또는 보호된 CI가 담당한다.
별도 온라인 서비스/새 PKI/특정 인원수는 강제하지 않지만, candidate에서 승인 목록을 자동 복사하는 자기 승인은 허용하지 않는다.
발행 이력은 approvalID·reviewer/CI identity·시점·report 위치/원 SHA·정확한 tuple과 실행 근거를 추적할 수 있어야 한다.
보고서 원문과 실행 로그의 포맷/크기·보관/회수 도구는 독립 경로의 설계·검증 대상이며 이 runtime decoder가 임의로 읽지 않는다.
해당 보고서 생성기 구현 전에는 그 I/O·참조/크기·필수 사례를 고정한다. 현재 기술 정책은 새 public report wire나 runtime report parser를 만들지 않는다.

실제 승인에는 최소 다음 근거가 필요하다.

- exact profile/policy·원 pin·ADR-085 세 hash와 원 terms ID/SHA/전체 descriptor·version map의 일치.
- Go producer/reader의 해당 동작과 실제 Compute Normalizer/Reconstruction 정상·거절 실행 및 결과 검증.
- decimal 원문/8-field wire projection·실제 지원 product/scope/catalog의 대응과 원 receipt 읽기 의미.
- 검증 도구/실행 결과와 **최종 배포 artifact**의 추적 가능한 대응. source tree hash·Python interpreter SHA·다른 test binary만의 통과로 대체하지 않음.

Go producer와 reader가 같은 최종 artifact에 포함되면 같은 digest를 사용할 수 있다. 역할은 구분해서 기록한다.
Compute는 실행 코드/의존성이 결속된 immutable image 또는 동등한 최종 artifact를 식별한다. tag/commit만으로 대체하지 않는다.
실행물 종류·측정 대상/알고리즘/플랫폼은 해당 release audit에 고정하며 서로 다른 digest 대상을 같은 것으로 취급하지 않는다.
검증 뒤 build를 다시 만들거나 Compute 실행물이 바뀌면 그 조합의 대응을 다시 확인한다.
rolling 배포의 혼재 실행물을 지원한다고 자동 추정하지 않으며 실제 dispatch 대상의 승인/차단을 execution 경계에서 확인한다.

report는 독립 입력과 실제 결과를 결속하고, evidence/manifest/release의 **완성 byte SHA를 필수 입력으로 삼지 않는다**.
완성 공급물은 기존 release가 연결하고 보호된 expected SHA가 고정한다. 공급 artifact/approval record를
자신의 SHA가 evidence/build 근거가 될 binary에 embed해 순환을 만들지 않는다.

## catalog·교체·실패

catalog 전체란 **승인 profile이 선언한 지원 instrument 집합 전체**다. 거래소 전체 instrument 지원을 강제하지 않는다.
이번에 신규 product/instrument 목록이나 USDT 외 지원을 채택하지 않는다. 실제 최초 목록은 승인 전에 Context의 허용 범위와
실제 Compute 지원에 대조하고, 제품 의미를 넓혀야 하면 Context부터 변경한다.
요청/실행에서 current catalog로 채우거나 부분집합을 다시 선택하지 않는다.

installer는 유한 caller deadline에서 동기적으로 하나의 준비만 수행한다. source Open/Read/Close·verifier는 그 수명에 협조해야 하며
취소 확인을 추가했다는 이유로 비협조적 OS I/O의 wall-clock 상한을 보장하지 않는다. 임시 goroutine을 남기는 강제 timeout wrapper는 도입하지 않는다.
모든 file/root handle은 성공·오류·취소에 정리하고 반환 resolver는 파일·승인 record reader·준비 Context를 보유하지 않는다.
실패는 nil resolver와 기존 안전한 Unavailable/취소/deadline으로 분류한다. 경로/원 JSON/driver 오류를 public 메시지로 노출하지 않는다.

| 상황 | 정책 |
|---|---|
| 최초 준비 실패 | 신규 Import 활성화 불가. 빈/default 승인·자동 다운로드·이전 release fallback 없음 |
| 새 후보 준비 실패 | 기존 불변 snapshot을 변경하지 않음. 새 배포/전환을 성공으로 보고하지 않음 |
| 정상 원 receipt replay | 현재 authority/Guard와 원 읽기 metadata로 판단. 현재 release/terms/binary 가용성을 추가 요구하지 않음 |
| 이미 접수한 실행 | 원 pin/terms와 해당 execution의 현재 지원/차단 규칙 적용. installer 오류만으로 자동 취소·repin하지 않음 |
| 정상 교체 | 새 불변 artifact 디렉터리·대응 approval record·anchor·build 구성을 함께 배포하고 프로세스 재시작. in-place 수정/hot reload 없음 |
| 긴급 회수 | 신규 admission과 필요한 execution 차단을 확인하고 drain/배포 조치 수행. 파일/record 삭제만으로 기존 snapshot이 철회됐다고 선언하지 않음 |

installer가 정상 교체를 위해 이전 snapshot을 보유하는 manager를 새로 만드는 것은 아니다. 현재 단일 snapshot 준비 계약을 유지한다.
현재 기술 readiness·role별 기동 동작은 변경하지 않는다. 향후 runtime 연결 시 신규 Import를 제공하도록 구성된 role이
공급 실패에도 준비 완료로 표시되거나 신규 접수를 허용해서는 안 된다. 전역 종료/operation별 readiness 연결은 별도 runtime 작업이다.
서비스 전체 종료를 원 receipt의 새 유효성 조건으로 삼거나 읽기 metadata 수명을 줄이지 않는다.

## 다음 구현과 수용

다음 단위는 local file installer·approval record Schema/strict decoder·exact verifier·명시적 모듈 조립 API와
임시 디렉터리 기반 테스트로 한정한다. 경로/신뢰 입력을 Options로 받고 env/runtime hook은 연결하지 않는다. 후속 [runtime 연결 설계](import-pin-runtime-integration.md)에서 config/startup 우선안과 실제 권위/DB/ID·승인 공급 gate를 구분했다.
파일 접근은 해당 모듈의 실제 Adapter에서, 상세 연결은 internal/composition에서 수행한다.
공유 수요가 없는 platform 파일 프레임워크·별도 승인 서비스·계층별 module.go는 만들지 않는다.

| ID | 필요한 격리 수용 |
|---|---|
| IPI-A01 | 정상 flat 묶음·보호된 승인 record/외부 anchor/actual build가 모두 맞을 때 단 하나의 resolver 반환 |
| IPI-A02 | traversal·root 밖 link/reparse·root 안 link·directory/device/pipe 등 비정규 파일·과다 entry·누락/미참조 거절. 지원 OS별 open 경합/자원 정리 확인 |
| IPI-A03 | 승인 record의 byte/depth/개수/Unicode/중복/unknown/literal 경계·중복 binding·whole set 불일치 거절 |
| IPI-A04 | report SHA는 같아도 policy/pin/terms/build/profile이 다르면 거절. 동일 terms version의 actual descriptor 변경·다른 실제 배포 build 거절 |
| IPI-A05 | 오류/취소/Close 실패에 nil resolver·기존 안전한 오류·열린 자원 정리. 취소 시험과 비협조적 I/O의 한계를 구분 |
| IPI-A06 | 준비 뒤 파일/입력 변경·준비 Context 종료에도 원 snapshot 보존, Resolve/원 receipt에 공급 재읽기 없음 |

위 테스트에는 synthetic 승인 기록을 사용할 수 있지만 실제 지원 승인이라고 표시하지 않는다.
실제 catalog/build/report·권한/mount 보호·승인/회수·Compute 혼재/차단 전파·기동/HTTP/readiness는 활성화 전에 별도 수용한다.
DB history/migration·legacy proof/decoder·Core TR writer 중단/backup restore도 기존 gate로 남긴다.
정책 채택이나 installer 회귀 성공을 그 운영 증거로 대체하지 않으며, 해당 근거 부재를 다른 기능의 격리 개발 전체 중단으로 확대하지 않는다.
