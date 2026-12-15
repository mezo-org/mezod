import { expect } from "chai"
import { ethers } from "hardhat"
import {
  loadFixture,
  time,
} from "@nomicfoundation/hardhat-network-helpers"

const MINTER_DELAY = 5 * 24 * 60 * 60
const CAP = ethers.parseEther("1000")

describe("MezoBTC", function () {
  async function fixture() {
    const [owner, minter, burner, pauser, user, other] =
      await ethers.getSigners()

    const MezoBTC = await ethers.getContractFactory("MezoBTC")
    const token = await MezoBTC.deploy()

    return { token, owner, minter, burner, pauser, user, other }
  }

  // Deploys the token with an active minter, a burner and a mint cap.
  async function configuredFixture() {
    const f = await fixture()
    const { token, owner, minter, burner } = f

    await token.connect(owner).setMintCap(CAP)
    await token.connect(owner).proposeMinter(minter.address)
    await time.increase(MINTER_DELAY)
    await token.connect(owner).activateMinter(minter.address)
    await token.connect(owner).setBurner(burner.address, true)

    return f
  }

  describe("deployment", function () {
    it("should set the name, the symbol and the decimals", async function () {
      const { token } = await loadFixture(fixture)

      expect(await token.name()).to.equal("mezoBTC")
      expect(await token.symbol()).to.equal("mezoBTC")
      expect(await token.decimals()).to.equal(18)
    })

    it("should set the deployer as owner", async function () {
      const { token, owner } = await loadFixture(fixture)

      expect(await token.owner()).to.equal(owner.address)
    })

    it("should start with a zero mint cap and no roles", async function () {
      const { token, minter, burner, pauser } = await loadFixture(fixture)

      expect(await token.mintCap()).to.equal(0)
      expect(await token.minters(minter.address)).to.equal(false)
      expect(await token.burners(burner.address)).to.equal(false)
      expect(await token.pausers(pauser.address)).to.equal(false)
      expect(await token.paused()).to.equal(false)
    })

    it("should set MINTER_DELAY to 5 days", async function () {
      const { token } = await loadFixture(fixture)

      expect(await token.MINTER_DELAY()).to.equal(MINTER_DELAY)
    })
  })

  describe("proposeMinter", function () {
    context("when the owner calls it", function () {
      it("should record the activation time", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        await token.connect(owner).proposeMinter(minter.address)
        const expected = (await time.latest()) + MINTER_DELAY

        expect(await token.minterActivationTime(minter.address)).to.equal(
          expected,
        )
        expect(await token.minters(minter.address)).to.equal(false)
      })

      it("should emit MinterProposed", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        const tx = await token.connect(owner).proposeMinter(minter.address)
        const expected = (await time.latest()) + MINTER_DELAY

        await expect(tx)
          .to.emit(token, "MinterProposed")
          .withArgs(minter.address, expected)
      })

      it("should revert for the zero address", async function () {
        const { token, owner } = await loadFixture(fixture)

        await expect(
          token.connect(owner).proposeMinter(ethers.ZeroAddress),
        ).to.be.revertedWithCustomError(token, "ZeroAddress")
      })

      it("should revert if a proposal exists", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        await token.connect(owner).proposeMinter(minter.address)

        await expect(token.connect(owner).proposeMinter(minter.address))
          .to.be.revertedWithCustomError(token, "MinterProposalExists")
          .withArgs(minter.address)
      })

      it("should revert if the address is already a minter", async function () {
        const { token, owner, minter } = await loadFixture(configuredFixture)

        await expect(token.connect(owner).proposeMinter(minter.address))
          .to.be.revertedWithCustomError(token, "AlreadyMinter")
          .withArgs(minter.address)
      })
    })

    context("when a non-owner calls it", function () {
      it("should revert", async function () {
        const { token, user, minter } = await loadFixture(fixture)

        await expect(token.connect(user).proposeMinter(minter.address))
          .to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
          .withArgs(user.address)
      })
    })
  })

  describe("activateMinter", function () {
    context("when the owner calls it", function () {
      it("should revert before the delay ends", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        await token.connect(owner).proposeMinter(minter.address)
        const activationTime = await token.minterActivationTime(
          minter.address,
        )
        await time.increase(MINTER_DELAY - 10)

        await expect(token.connect(owner).activateMinter(minter.address))
          .to.be.revertedWithCustomError(token, "MinterDelayNotElapsed")
          .withArgs(minter.address, activationTime)
      })

      it("should activate the minter after the delay", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        await token.connect(owner).proposeMinter(minter.address)
        await time.increase(MINTER_DELAY)

        await expect(token.connect(owner).activateMinter(minter.address))
          .to.emit(token, "MinterSet")
          .withArgs(minter.address, true)

        expect(await token.minters(minter.address)).to.equal(true)
        expect(await token.minterActivationTime(minter.address)).to.equal(0)
      })

      it("should revert if no proposal exists", async function () {
        const { token, owner, minter } = await loadFixture(fixture)

        await expect(token.connect(owner).activateMinter(minter.address))
          .to.be.revertedWithCustomError(token, "NoMinterProposal")
          .withArgs(minter.address)
      })
    })

    context("when a non-owner calls it", function () {
      it("should revert", async function () {
        const { token, owner, user, minter } = await loadFixture(fixture)

        await token.connect(owner).proposeMinter(minter.address)
        await time.increase(MINTER_DELAY)

        await expect(token.connect(user).activateMinter(minter.address))
          .to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
          .withArgs(user.address)
      })
    })
  })

  describe("cancelMinterProposal", function () {
    it("should delete the proposal", async function () {
      const { token, owner, minter } = await loadFixture(fixture)

      await token.connect(owner).proposeMinter(minter.address)

      await expect(token.connect(owner).cancelMinterProposal(minter.address))
        .to.emit(token, "MinterProposalCancelled")
        .withArgs(minter.address)

      expect(await token.minterActivationTime(minter.address)).to.equal(0)

      await time.increase(MINTER_DELAY)
      await expect(
        token.connect(owner).activateMinter(minter.address),
      ).to.be.revertedWithCustomError(token, "NoMinterProposal")
    })

    it("should revert if no proposal exists", async function () {
      const { token, owner, minter } = await loadFixture(fixture)

      await expect(token.connect(owner).cancelMinterProposal(minter.address))
        .to.be.revertedWithCustomError(token, "NoMinterProposal")
        .withArgs(minter.address)
    })

    it("should let a pauser cancel the proposal", async function () {
      const { token, owner, pauser, minter } = await loadFixture(fixture)

      await token.connect(owner).setPauser(pauser.address, true)
      await token.connect(owner).proposeMinter(minter.address)

      await expect(token.connect(pauser).cancelMinterProposal(minter.address))
        .to.emit(token, "MinterProposalCancelled")
        .withArgs(minter.address)

      await time.increase(MINTER_DELAY)
      await expect(
        token.connect(owner).activateMinter(minter.address),
      ).to.be.revertedWithCustomError(token, "NoMinterProposal")
    })

    it("should let the owner propose again after a cancel", async function () {
      const { token, owner, minter } = await loadFixture(fixture)

      await token.connect(owner).proposeMinter(minter.address)
      await token.connect(owner).cancelMinterProposal(minter.address)
      await token.connect(owner).proposeMinter(minter.address)
      await time.increase(MINTER_DELAY)
      await token.connect(owner).activateMinter(minter.address)

      expect(await token.minters(minter.address)).to.equal(true)
    })

    it("should revert when another address calls it", async function () {
      const { token, owner, user, minter } = await loadFixture(fixture)

      await token.connect(owner).proposeMinter(minter.address)

      await expect(
        token.connect(user).cancelMinterProposal(minter.address),
      ).to.be.revertedWithCustomError(token, "NotPauserOrOwner")
    })

    it("should revert when a removed pauser calls it", async function () {
      const { token, owner, pauser, minter } = await loadFixture(fixture)

      await token.connect(owner).setPauser(pauser.address, true)
      await token.connect(owner).setPauser(pauser.address, false)
      await token.connect(owner).proposeMinter(minter.address)

      await expect(
        token.connect(pauser).cancelMinterProposal(minter.address),
      ).to.be.revertedWithCustomError(token, "NotPauserOrOwner")
    })
  })

  describe("removeMinter", function () {
    it("should remove the minter immediately", async function () {
      const { token, owner, minter, user } =
        await loadFixture(configuredFixture)

      await expect(token.connect(owner).removeMinter(minter.address))
        .to.emit(token, "MinterSet")
        .withArgs(minter.address, false)

      expect(await token.minters(minter.address)).to.equal(false)
      await expect(
        token.connect(minter).mint(user.address, 1),
      ).to.be.revertedWithCustomError(token, "NotMinter")
    })

    it("should cancel a pending proposal", async function () {
      const { token, owner, other } = await loadFixture(configuredFixture)

      await token.connect(owner).proposeMinter(other.address)

      await expect(token.connect(owner).removeMinter(other.address))
        .to.emit(token, "MinterProposalCancelled")
        .withArgs(other.address)
      expect(await token.minterActivationTime(other.address)).to.equal(0)

      await time.increase(MINTER_DELAY)
      await expect(
        token.connect(owner).activateMinter(other.address),
      ).to.be.revertedWithCustomError(token, "NoMinterProposal")
    })

    it("should not emit MinterProposalCancelled without a proposal", async function () {
      const { token, owner, minter } = await loadFixture(configuredFixture)

      await expect(
        token.connect(owner).removeMinter(minter.address),
      ).to.not.emit(token, "MinterProposalCancelled")
    })

    it("should let the owner propose a removed minter again", async function () {
      const { token, owner, minter, user } =
        await loadFixture(configuredFixture)

      await token.connect(owner).removeMinter(minter.address)
      await token.connect(owner).proposeMinter(minter.address)
      await time.increase(MINTER_DELAY)
      await token.connect(owner).activateMinter(minter.address)
      await token.connect(minter).mint(user.address, 1)

      expect(await token.balanceOf(user.address)).to.equal(1)
    })

    it("should revert when a non-owner calls it", async function () {
      const { token, user, minter } = await loadFixture(configuredFixture)

      await expect(
        token.connect(user).removeMinter(minter.address),
      ).to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
    })
  })

  describe("mint", function () {
    it("should mint to the account", async function () {
      const { token, minter, user } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, ethers.parseEther("10"))

      expect(await token.balanceOf(user.address)).to.equal(
        ethers.parseEther("10"),
      )
      expect(await token.totalSupply()).to.equal(ethers.parseEther("10"))
    })

    it("should allow a mint up to the cap", async function () {
      const { token, minter, user } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, CAP)

      expect(await token.totalSupply()).to.equal(CAP)
    })

    it("should revert above the cap", async function () {
      const { token, minter, user } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, CAP - 1n)

      await expect(token.connect(minter).mint(user.address, 2))
        .to.be.revertedWithCustomError(token, "MintCapExceeded")
        .withArgs(CAP + 1n, CAP)
    })

    it("should revert when the cap is zero", async function () {
      const { token, owner, minter, user } = await loadFixture(fixture)

      await token.connect(owner).proposeMinter(minter.address)
      await time.increase(MINTER_DELAY)
      await token.connect(owner).activateMinter(minter.address)

      await expect(token.connect(minter).mint(user.address, 1))
        .to.be.revertedWithCustomError(token, "MintCapExceeded")
        .withArgs(1, 0)
    })

    it("should revert for a proposed minter that is not active", async function () {
      const { token, owner, other, user } =
        await loadFixture(configuredFixture)

      await token.connect(owner).proposeMinter(other.address)

      await expect(
        token.connect(other).mint(user.address, 1),
      ).to.be.revertedWithCustomError(token, "NotMinter")
    })

    it("should revert for a non-minter", async function () {
      const { token, user } = await loadFixture(configuredFixture)

      await expect(
        token.connect(user).mint(user.address, 1),
      ).to.be.revertedWithCustomError(token, "NotMinter")
    })

    it("should revert when minting is paused", async function () {
      const { token, owner, minter, user } =
        await loadFixture(configuredFixture)

      await token.connect(owner).pause()

      await expect(
        token.connect(minter).mint(user.address, 1),
      ).to.be.revertedWithCustomError(token, "EnforcedPause")
    })
  })

  describe("burn", function () {
    it("should burn from the balance of the burner", async function () {
      const { token, minter, burner } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(burner.address, 100)
      await token.connect(burner).burn(40)

      expect(await token.balanceOf(burner.address)).to.equal(60)
      expect(await token.totalSupply()).to.equal(60)
    })

    it("should burn the tokens of a holder after transferFrom", async function () {
      const { token, minter, burner, user } =
        await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, 100)
      await token.connect(user).approve(burner.address, 100)
      await token
        .connect(burner)
        .transferFrom(user.address, burner.address, 100)
      await token.connect(burner).burn(100)

      expect(await token.balanceOf(user.address)).to.equal(0)
      expect(await token.balanceOf(burner.address)).to.equal(0)
      expect(await token.totalSupply()).to.equal(0)
    })

    it("should free capacity under the cap", async function () {
      const { token, minter, burner } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(burner.address, CAP)
      await token.connect(burner).burn(10)
      await token.connect(minter).mint(burner.address, 10)

      expect(await token.totalSupply()).to.equal(CAP)
    })

    it("should work when minting is paused", async function () {
      const { token, owner, minter, burner } =
        await loadFixture(configuredFixture)

      await token.connect(minter).mint(burner.address, 100)
      await token.connect(owner).pause()
      await token.connect(burner).burn(100)

      expect(await token.balanceOf(burner.address)).to.equal(0)
    })

    it("should revert for a non-burner", async function () {
      const { token, minter, user } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, 100)

      await expect(
        token.connect(user).burn(1),
      ).to.be.revertedWithCustomError(token, "NotBurner")
    })

    it("should revert above the balance", async function () {
      const { token, minter, burner } = await loadFixture(configuredFixture)

      await token.connect(minter).mint(burner.address, 10)

      await expect(
        token.connect(burner).burn(11),
      ).to.be.revertedWithCustomError(token, "ERC20InsufficientBalance")
    })
  })

  describe("setBurner", function () {
    it("should add and remove a burner", async function () {
      const { token, owner, burner } = await loadFixture(fixture)

      await expect(token.connect(owner).setBurner(burner.address, true))
        .to.emit(token, "BurnerSet")
        .withArgs(burner.address, true)
      expect(await token.burners(burner.address)).to.equal(true)

      await token.connect(owner).setBurner(burner.address, false)
      expect(await token.burners(burner.address)).to.equal(false)
    })

    it("should revert when a non-owner calls it", async function () {
      const { token, user, burner } = await loadFixture(fixture)

      await expect(
        token.connect(user).setBurner(burner.address, true),
      ).to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
    })
  })

  describe("setMintCap", function () {
    it("should set the cap", async function () {
      const { token, owner } = await loadFixture(fixture)

      await expect(token.connect(owner).setMintCap(CAP))
        .to.emit(token, "MintCapSet")
        .withArgs(CAP)
      expect(await token.mintCap()).to.equal(CAP)
    })

    it("should stop minting but keep balances if set below the supply", async function () {
      const { token, owner, minter, user } =
        await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, 500)
      await token.connect(owner).setMintCap(100)

      expect(await token.balanceOf(user.address)).to.equal(500)
      await expect(
        token.connect(minter).mint(user.address, 1),
      ).to.be.revertedWithCustomError(token, "MintCapExceeded")
    })

    it("should revert when a non-owner calls it", async function () {
      const { token, user } = await loadFixture(fixture)

      await expect(
        token.connect(user).setMintCap(CAP),
      ).to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
    })
  })

  describe("pause and unpause", function () {
    it("should let a pauser pause", async function () {
      const { token, owner, pauser } = await loadFixture(fixture)

      await expect(token.connect(owner).setPauser(pauser.address, true))
        .to.emit(token, "PauserSet")
        .withArgs(pauser.address, true)

      await token.connect(pauser).pause()

      expect(await token.paused()).to.equal(true)
    })

    it("should let the owner pause", async function () {
      const { token, owner } = await loadFixture(fixture)

      await token.connect(owner).pause()

      expect(await token.paused()).to.equal(true)
    })

    it("should revert when another address pauses", async function () {
      const { token, user } = await loadFixture(fixture)

      await expect(token.connect(user).pause()).to.be.revertedWithCustomError(
        token,
        "NotPauserOrOwner",
      )
    })

    it("should revert when a removed pauser pauses", async function () {
      const { token, owner, pauser } = await loadFixture(fixture)

      await token.connect(owner).setPauser(pauser.address, true)
      await token.connect(owner).setPauser(pauser.address, false)

      await expect(
        token.connect(pauser).pause(),
      ).to.be.revertedWithCustomError(token, "NotPauserOrOwner")
    })

    it("should not let a pauser unpause", async function () {
      const { token, owner, pauser } = await loadFixture(fixture)

      await token.connect(owner).setPauser(pauser.address, true)
      await token.connect(pauser).pause()

      await expect(
        token.connect(pauser).unpause(),
      ).to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
    })

    it("should let the owner unpause and minting continue", async function () {
      const { token, owner, minter, user } =
        await loadFixture(configuredFixture)

      await token.connect(owner).pause()
      await token.connect(owner).unpause()
      await token.connect(minter).mint(user.address, 1)

      expect(await token.balanceOf(user.address)).to.equal(1)
    })

    it("should not block transfers", async function () {
      const { token, owner, minter, user, other } =
        await loadFixture(configuredFixture)

      await token.connect(minter).mint(user.address, 100)
      await token.connect(owner).pause()
      await token.connect(user).transfer(other.address, 40)

      expect(await token.balanceOf(other.address)).to.equal(40)
    })

    it("should revert when minting is already paused", async function () {
      const { token, owner } = await loadFixture(fixture)

      await token.connect(owner).pause()

      await expect(token.connect(owner).pause()).to.be.revertedWithCustomError(
        token,
        "EnforcedPause",
      )
    })

    it("should revert when a non-owner sets a pauser", async function () {
      const { token, user, pauser } = await loadFixture(fixture)

      await expect(
        token.connect(user).setPauser(pauser.address, true),
      ).to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
    })
  })

  describe("ownership", function () {
    it("should use a 2-step transfer", async function () {
      const { token, owner, user } = await loadFixture(fixture)

      await token.connect(owner).transferOwnership(user.address)
      expect(await token.owner()).to.equal(owner.address)
      expect(await token.pendingOwner()).to.equal(user.address)

      await token.connect(user).acceptOwnership()
      expect(await token.owner()).to.equal(user.address)
    })

    it("should not let the owner renounce the ownership", async function () {
      const { token, owner } = await loadFixture(fixture)

      await expect(
        token.connect(owner).renounceOwnership(),
      ).to.be.revertedWithCustomError(token, "RenounceOwnershipDisabled")
      expect(await token.owner()).to.equal(owner.address)
    })

    it("should revert when a non-owner renounces", async function () {
      const { token, user } = await loadFixture(fixture)

      await expect(token.connect(user).renounceOwnership())
        .to.be.revertedWithCustomError(token, "OwnableUnauthorizedAccount")
        .withArgs(user.address)
    })
  })
})

describe("MezoBTCDeployer", function () {
  async function fixture() {
    const MezoBTCDeployer = await ethers.getContractFactory("MezoBTCDeployer")
    const deployer = await MezoBTCDeployer.deploy()
    return { deployer }
  }

  it("should deploy the token at the CREATE2 address", async function () {
    const { deployer } = await loadFixture(fixture)

    await expect(deployer.deployToken()).to.emit(deployer, "TokenDeployed")

    const MezoBTC = await ethers.getContractFactory("MezoBTC")
    const expected = ethers.getCreate2Address(
      await deployer.getAddress(),
      await deployer.SALT(),
      ethers.keccak256(MezoBTC.bytecode),
    )
    expect(await deployer.token()).to.equal(expected)
  })

  it("should start the ownership transfer to the governance", async function () {
    const { deployer } = await loadFixture(fixture)

    await deployer.deployToken()
    const token = await ethers.getContractAt("MezoBTC", await deployer.token())

    expect(await token.owner()).to.equal(await deployer.getAddress())
    expect(await token.pendingOwner()).to.equal(await deployer.GOVERNANCE())
  })

  it("should deploy the token with no roles and a zero cap", async function () {
    const { deployer } = await loadFixture(fixture)

    await deployer.deployToken()
    const token = await ethers.getContractAt("MezoBTC", await deployer.token())

    expect(await token.mintCap()).to.equal(0)
    expect(await token.totalSupply()).to.equal(0)
  })

  it("should revert on a second deployment", async function () {
    const { deployer } = await loadFixture(fixture)

    await deployer.deployToken()

    await expect(deployer.deployToken()).to.be.revertedWithCustomError(
      deployer,
      "TokenAlreadyDeployed",
    )
  })
})
