# Import pin 지원 후보·legacy 조사 기록

기준일: 2026-11-21. Go main `d8f5a962c273abefa4557776e2252518d00e4487`(#103), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828`,
Compute `34dd189b458e379522014b68ef0a051e771b00d8`, Core `6ff004abb48bb33f8ad9b4122b9542f7285e1e7e`를 기준으로 조사했다.
#102는 착수 시 미병합이었고 이 작업에 포함하지 않았다. 에이전트는 PR merge·main push를 하지 않는다.
[지원 후보/격리 구현 순서](../../docs/design/import-pin-support-candidate.md)와 [legacy inventory 절차](../../docs/design/import-pin-legacy-inventory.md)의 실행 근거다.

## 파일과 실제 실행

| 파일 | 역할 |
|---|---|
| [probe-compute.py](probe-compute.py) | 신뢰한 로컬 Compute checkout의 source/fixture를 호출하는 operator-only 관측. runtime/CI dependency 아님 |
| [source-candidate.json](source-candidate.json) | 현 registry+synthetic terms의 derived pin과 관측. canonical golden vector·승인 manifest 아님 |
| [preflight.sql](preflight.sql) | READ ONLY 관계/column/제약의 public 사전 조사와 전체 schema의 필수 관계 수 |
| [profile-survey.sql](profile-survey.sql) | bounded 형태·원 Session/parent/create mapping의 비식별 집계. row-level proof 아님 |
| [local-survey.json](local-survey.json) | DB명/주소/role·ID/key/raw pin을 제외한 로컬 관측 시점·관련 관계와 집계 |

probe는 기존 Go의 **Python 정적 reference checker**를 사용한다. 실제 Go hasher·현재 배포 binary를 실행했다는 뜻이 아니다.
기존 Compute tests의 helper를 사용하고 서비스/DB/HTTP를 기동하지 않는다. 소스 checkout은 operator가 지정하며 설치된 Python 의존성이 필요하다.
이 관측 script는 현 bridge가 hash 변조를 허용하는 알려진 차이까지 assert한다. 지원 승인 시험으로 CI에 편입하지 않으며, Compute가 해당 경계를 고치면 관측/기대도 source와 함께 재검토한다.
sourceCandidate의 fixtureTerms는 원 helper 값을 보존했고, 표현을 바꾼 decimal 왕복 입력은 별도 decimalRoundtripFixture다.

```powershell
# Go 저장소 root. 신뢰한 checkout/해당 Compute 개발 환경을 명시한다.
$computeRoot = 'C:\develop\refinvest\compute-api\refinvest'
$computePython = Join-Path $computeRoot '.venv/Scripts/python.exe'
& $computePython -B engineering/import-pin-readiness/probe-compute.py --compute-root $computeRoot
```

별도로 Compute root에서 아래 기존 테스트를 실행했다. cacheprovider·bytecode 쓰기는 비활성화했다.

```powershell
$computeTests = @(
    'tests/test_trading_normalization_input_identity.py'
    'tests/test_trading_review_engine.py'
    'tests/test_trading_review_parser.py'
    'tests/test_trading_review_determinism.py'
    'tests/test_trading_review_worker_runtime.py::test_child_reads_verified_artifacts_and_invokes_production_engine'
)
Push-Location $computeRoot
try {
    & $computePython -B -m pytest -q -p no:cacheprovider @computeTests
} finally {
    Pop-Location
}
```

**62 passed**. 마지막 child test는 실제 engine 함수를 호출하되 HTTP downloader를 대체한 기존 test이며, 실제 원격 fetch/process/DB/E2E 성공을 의미하지 않는다.
별도 source probe는 matching bridge·잘못된 version/map 거절·세 hash 변조 허용·actual terms 변경 미검사·decimal codec 왕복·USDC identity 거절을 확인했다.
synthetic 직접 engine 실행에서 episode/eligible은 각각 1개였다. 실제 승인 전체 catalog/보고서는 없다.

## 로컬 DB 관측

Core `.env` 설정 후보와 integration `.env.local`의 loopback 연결을 사용했다. credential은 stdin/메모리로만 전달하고 파일/출력에 복사하지 않았다.
default_transaction_read_only=on·connect timeout 5s, 각 SQL의 READ ONLY/REPEATABLE READ·8s statement/1s lock/15s idle와 ROLLBACK을 사용했다.
DDL/DML·migration/history 변경·proof 설치·원 row 보정·서비스 시작/중단은 수행하지 않았다.

| 항목 | 로컬 Core 설정 후보 | integration public |
|---|---|---|
| PostgreSQL | 16.4 | 16.4 |
| 조사한 public 필수 TR 관계 | 없음, data survey 미실행 | 네 관계 존재 |
| 전체 schema의 네 필수 이름 관계/해당 schema 수 | 0 / 0 | 319 / 80, test schema를 target으로 자동 선택하지 않음 |
| native Origin/artifact 관계·Session native 표시 | 관측 안 됨 | 관측 안 됨 |
| public Flyway history / filename 장부 | 없음 / 없음 | 없음 / 있음. checksum/전체 적용 증거 아님 |
| Session / create mapping | 미실행이며 0건 승인 아님 | 각각 111 |
| pin bytes / bounded unique N/R object | 미실행 | 모두 1141 bytes / 111개 |
| nonempty terms map / Analytics key / policy tuple | 미실행 | 111 / 0 / 1 |
| 중복 key·JSONB 미지원·예산 초과 | 미실행 | 각각 0 |
| parent/owner·missing/multiple mapping 신호 | 미실행 | 집계상 각각 0 |

preflight와 data survey는 서로 독립 RR snapshot이며 두 DB도 동일 snapshot이 아니다. 전체 인계 target/schema/history나 row-level identity를 확인한 결과가 아니다.
JSONB 집계는 저장된 TEXT를 변경하지 않는다. SQL parse 예산 초과·형식 미지원과 새 Domain/legacy 손상 판정을 혼동하지 않는다.
실제 정상/retired decoder를 선정하거나 native/legacy proof row를 만들지 않았다.

## SQL 부정 입력 검증

profile-survey의 bounded/parsed CTE와 projection을 그대로 사용하고 table 입력만 parameterized VALUES 8개로 대체해 읽기 전용 실행했다.
정상 empty/nonempty terms 객체, 중복 key, malformed text, NUL escape/JSONB 미지원, 32 KiB 초과, 배열, NaN을 포함한다.
예상 집계는 전체 8·정상 bounded object 2·중복 1·JSONB 미지원 1·예산 초과 1·N/R 객체 2·empty/nonempty terms 각각 1이었다.
초기 검사는 NUL 객체를 중복에 합산해 실패했다. jsonb 입력 가능성을 별도 검사하고 parse 대상 자체를 먼저 제한하도록 수정한 뒤 8개 기대값을 통과했다.
보완한 최종 SQL로 실제 로컬 집계도 다시 확인했다. 테이블/행/임시 관계를 생성하지 않았다.

## 검증 범위와 남은 것

전체 Markdown 275개·상대 링크 1942개, 변경 문서 링크 401개·anchor 9개·고정 source 21개와 SQL의 읽기 전용 statement 범위/원 candidate 재현을 검사했다. 변경 17개 파일의 범위와 사용자/환경 파일 20개 보존을 확인했다. PR의 정확 head CI는 별도로 확인한다.
source probe/62개 기존 테스트·로컬 aggregate/8개 SQL guard는 **실제 지원 승인/행별 legacy proof·Go provider/SQL Store·운영 수용**을 뜻하지 않는다.
Go runtime source·DTO/Port·migration·Context/OpenAPI/Compute/Core/Web source는 변경하지 않았다.

실제 인계 target/데이터 존재, history/producer/원 request witness와 행별 binding, actual catalog·배포 실행물/지원 report·신뢰 공급/회수는 남아 있다.
Go 신규 identity 격리 구현은 이러한 운영 근거 없이 공식 oracle로 진행할 수 있다. 기존 reader/receipt를 소급 검증/재작성하는 변경이나 실제 서비스 활성화로 확대하지 않는다.
