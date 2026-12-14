{ pkgs }:

with pkgs;
[
  # Ansible
  ansible
  ansible-lint

  # Docker
  docker

  # Terraform
  terraform
  terraform-ls
  tflint

  # ESP
  platformio

  # AI
  codexbar

  # Misc
  shottr
]
