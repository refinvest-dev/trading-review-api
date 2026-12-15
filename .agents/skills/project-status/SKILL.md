---
name: project-status
description: Trading Review Go 저장소의 현재 진행 상황(구현·격리 검증·실제 수용·남은 gate, 최근 merge와 열린 작업)을 문서와 git 증거로 요약하고 상태 문서의 drift를 찾는다. 진행 상황 질문이나 다음 작업 범위를 고르기 전에 사용한다.
---

# 진행 상황 파악

## 1. git 증거

```sh
git branch --show-current
git status --short
git log --merges --date=short --format='%ad %s' -25
gh pr list --state open        # gh가 없거나 인증이 없으면 생략하고 그 사실을 적는다
```

## 2. 상태 문서

필요한 절만 읽는다.

- `engineering/IMPLEMENTATION_STATUS.md`: 기준일, "구현·미구현" 표, "현재 코드와 증거"
- `engineering/DESIGN_READINESS.md`: "업무별 현재 상태"
- 특정 업무는 `docs/design/README.md`에서 해당 행을 골라 연결된 검증 기록을 연다.
- 제품 채택 여부는 `../../context/docs/DECISIONS.md`의 해당 ADR로 확인한다.

## 3. drift 점검

- 최근 merge 브랜치 이름의 기능이 구현 현황 표나 준비도에 반영됐는지 확인한다.
- 문서 기준일이 최근 merge보다 오래됐으면 표시한다(표 행은 갱신됐을 수 있으므로 행 단위로 확인).
- 깨진 링크는 `python -B scripts/check-doc-links.py`로 확인한다.

## 4. 보고 형식

업무 영역별로 다음을 구분한다. 문서 수나 PR 수로 완료율을 산정하지 않는다.

| 영역 | 구현(격리) | 실제 수용(E2E·서비스) | 남은 gate/운영 | 근거 |
|---|---|---|---|---|

설계 문서·정적 schema·격리 실험·실제 업무/운영 증거를 섞지 않는다(`docs/architecture/26-test-reference-docs.md`).
마지막에 drift와 다음 작업 후보를 적되, 범위 확대는 사용자가 정한다(AGENTS.md "현재 작업 단계").
