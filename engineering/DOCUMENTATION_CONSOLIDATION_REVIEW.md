# 설계 진입점·준비도 문서 정리 기록

작성일:2026-11-16. Go 기준 `4c4fec2a6296ba8b11531aa3bdcce1816d6ace81`, Context 읽기 기준 `15255530729434f2c203404c9d2614cfa397502b`.
이번 작업은 Go Markdown만 정리하며 Context 정책·업무 코드·SQL/실험/CI 설정·환경 파일은 바꾸지 않는다.

## 변경 결과

[업무별 문서 지도](../docs/design/README.md)와 [현재 준비도](DESIGN_READINESS.md)를 작성했다.
문서 작성·제품/기술 결정·실제 검증을 분리하고 남은 조건을 정책·기술·운영으로 나눴다. 기존 ADR/WF/WFP/모듈 항목을 재사용하며 새 public Scenario ID를 만들지 않았다.
AGENTS/ARCHITECTURE의 누적 업무 진행 안내를 지도/준비도 연결로 바꿨다. 강제 경계·정합성·검증·Go/Git/PR·실행 기반 규칙은 보존한다.
IMPLEMENTATION_STATUS의 현재 코드/미구현 표와 source/증적은 보존하고 과거 진행 안내·이미 작성된 문서를 다음 작업으로 표현한 부분을 정리했다.
초기 설계 재검토에는 기록의 시점을 명시하고 최신 상태로 가는 경로를 앞에 둔다. Workflow의 오래된 미채택 설명은 ADR-080/081 채택 범위와 분리했다.
현재 정책 후보 ADR-082·private 수명/child/control·authority/실제 운영 조건을 임의 채택/완료 처리하지 않았다.

## 조사·검증 범위

선행 Context #78·Go #75 병합을 API로 확인했다. Go local main은 조사 시 원격보다 이전이었고 새 작업 브랜치를 최신 origin/main에서 만들었다. local main을 직접 갱신/push하거나 PR merge하지 않았다.
Core snapshot #142는 병합됐고 head `500a76d035751fb8950ce7f90b2417c1873b4195` 기존 CI 성공을 확인했다.
Core `c8d7fb5658e790dcfb2688aa93d9aa8ebedace46`에서 Context 위 기준 문서66개 sync 성공을 확인했다. Go snapshot 구축/새 E2E 증거가 아니다.
변경 문서/전체 상대 링크·anchor/fixed source·fence/공백·허용 범위·보호 파일20개 hash를 검사한다.
추가로 기존 H2/heading anchor·AGENTS 핵심 규칙·실제 구현 표/source 목록 보존과, 제거한 진입점 링크의 대상이 새 지도에서 계속 도달 가능한지 검사한다.
최종 집계·진입점 길이 전후·정확 head CI는 PR/로컬 기록에 남긴다. 코드/Go 테스트를 새로 추가하거나 로컬 업무 테스트를 실행하지 않는다.

## 미실행

새 정책 채택·schema/hash/vector·실제 SQL/FK/경합/UNKNOWN·HTTP/authority/Compute·운영 인계/backup restore/부하/E2E는 수행하지 않았다.
기존 CI의 기술 검사·과거 리뷰 성공을 새 업무 수용 증거로 재라벨하지 않는다. 이번 정리는 다음 작업의 소유자/닫을 조건을 찾는 경로를 개선한 것이다.
